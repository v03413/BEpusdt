package task

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"
	"github.com/spf13/cast"
	"github.com/v03413/bepusdt/app/conf"
	"github.com/v03413/bepusdt/app/log"
	"github.com/v03413/bepusdt/app/model"
	"github.com/v03413/bepusdt/app/utils"
)

// Nano 是区块格子（block lattice）结构，没有全局区块可扫，因此按收款地址轮询节点 RPC：
// receivable 取尚未被钱包接收的转入，account_history 取钱包已自动接收的转入，
// 两者都回到发送方的 send 区块，以 send 区块的哈希、金额、时间和确认状态为准。
// 只有节点确认（confirmed=true）的 send 才会进入订单匹配，Nano 确认即最终，无需再等区块偏移。

const (
	nanoReceivableCount = 1000
	nanoHistoryPage     = 100
	nanoHistoryMaxPages = 10
	nanoSeenTTL         = 24 * time.Hour
	nanoMaxBody         = 4 << 20
)

// 低于 0.000001 XNO 的转入视为粉尘，不参与匹配，避免被刷单挤占 receivable 窗口
var nanoDustRaw = new(big.Int).Exp(big.NewInt(10), big.NewInt(24), nil)

type nano struct {
	client *http.Client
	seen   sync.Map // send 区块哈希 -> 处理时间：已入队或早于订单的转入，不再重复入队、不再查询 blocks_info
}

var nn = newNano()

func newNano() *nano {
	return &nano{client: utils.NewHttpClient()}
}

func init() {
	Register(Task{Duration: time.Second * 5, Callback: nn.scan})
	Register(Task{Duration: time.Second * 3, Callback: nn.tradeConfirmHandle})
}

type nanoBlockInfo struct {
	BlockAccount   string `json:"block_account"`
	Amount         string `json:"amount"`
	Height         string `json:"height"`
	LocalTimestamp string `json:"local_timestamp"`
	Confirmed      string `json:"confirmed"`
	Subtype        string `json:"subtype"`
	Contents       struct {
		LinkAsAccount string `json:"link_as_account"`
	} `json:"contents"`
}

func (n *nano) scan(ctx context.Context) {
	endpoint := model.Endpoint(conf.Nano)
	if endpoint == "" {
		return
	}

	var watch = nanoWatchAddresses()
	if len(watch) == 0 {
		return
	}

	// 网络已确认区块数，仅用于后台 RPC 状态展示
	var count struct {
		Cemented string `json:"cemented"`
	}
	if err := n.call(ctx, endpoint, map[string]any{"action": "block_count"}, &count); err != nil {
		conf.RecordFailure(conf.Nano)
		log.Task.Warn(fmt.Sprintf("Nano 节点不可用: %v", err))

		return
	}
	conf.RecordSuccess(conf.Nano, count.Cemented)

	for addr, w := range watch {
		select {
		case <-ctx.Done():
			return
		default:
		}

		transfers, err := n.incoming(ctx, endpoint, addr, w.since, w.threshold)
		if err != nil {
			log.Task.Warn(fmt.Sprintf("Nano 地址扫描失败 %s: %v", addr, err))

			continue
		}

		var fresh = make([]transfer, 0, len(transfers))
		for _, t := range transfers {
			if _, loaded := n.seen.LoadOrStore(t.TxHash, time.Now()); loaded {
				continue
			}
			fresh = append(fresh, t)
		}
		if len(fresh) > 0 {
			transferQueue.In <- fresh
		}
	}

	n.seen.Range(func(k, v any) bool {
		if time.Since(v.(time.Time)) > nanoSeenTTL {
			n.seen.Delete(k)
		}

		return true
	})
}

type nanoWatch struct {
	since     time.Time // 该地址上最早一笔待收订单的创建时间
	threshold *big.Int  // receivable 的最小金额（raw），低于所有订单金额的转入不可能匹配
}

// nanoWatchAddresses 需要扫描的收款地址
func nanoWatchAddresses() map[string]nanoWatch {
	var orders []model.Order
	model.Db.Where("status in (?) and trade_type = ?", receivableOrderStatuses(), model.NanoXno).
		Where("expired_at > ?", time.Now().Add(model.GetLookbackHour())).
		Find(&orders)

	atom, _ := model.GetAtomicity(model.NanoXno)
	var result = make(map[string]nanoWatch)
	for _, o := range orders {
		addr := orderMatchAddress(o)
		created := time.Now()
		if o.CreatedAt != nil {
			created = o.CreatedAt.Time()
		}
		threshold := nanoThreshold(o, atom)

		w, ok := result[addr]
		if !ok {
			result[addr] = nanoWatch{since: created, threshold: threshold}

			continue
		}
		if created.Before(w.since) {
			w.since = created
		}
		if threshold.Cmp(w.threshold) < 0 {
			w.threshold = threshold
		}
		result[addr] = w
	}

	return result
}

// nanoThreshold 订单金额减去一个颗粒度（容纳四舍五入匹配模式），独占地址的订单不限金额
func nanoThreshold(o model.Order, atom decimal.Decimal) *big.Int {
	amount, err := decimal.NewFromString(o.Amount)
	if o.AddressLocked || err != nil {
		return new(big.Int).Set(nanoDustRaw)
	}

	raw := amount.Sub(atom).Shift(-conf.NanoXnoDecimals).BigInt()
	if raw.Cmp(nanoDustRaw) < 0 {
		return new(big.Int).Set(nanoDustRaw)
	}

	return raw
}

// incoming 返回地址 addr 在 since 之后收到的、已确认的转入
func (n *nano) incoming(ctx context.Context, endpoint, addr string, since time.Time, threshold *big.Int) ([]transfer, error) {
	var sends = make([]string, 0)
	var known = make(map[string]struct{})
	var add = func(hash string) {
		hash = strings.ToUpper(hash)
		if _, ok := known[hash]; ok || hash == "" {
			return
		}
		if _, done := n.seen.Load(hash); done {
			return
		}
		known[hash] = struct{}{}
		sends = append(sends, hash)
	}

	// 1. 尚未接收的转入
	var recv struct {
		Blocks json.RawMessage `json:"blocks"`
	}
	if err := n.call(ctx, endpoint, map[string]any{
		"action":    "receivable",
		"account":   addr,
		"count":     cast.ToString(nanoReceivableCount),
		"threshold": threshold.String(),
		"sorting":   "true",
	}, &recv); err != nil {
		return nil, err
	}
	var pending map[string]string
	if len(recv.Blocks) > 0 && string(recv.Blocks) != `""` {
		if err := json.Unmarshal(recv.Blocks, &pending); err != nil {
			return nil, fmt.Errorf("receivable: %w", err)
		}
	}
	// 返回满页说明还有更多未接收的转入没拿到，新订单的付款可能就在其中，不能当作没有付款
	if len(pending) >= nanoReceivableCount {
		return nil, fmt.Errorf("receivable: %d 笔未接收转入已达单页上限，请在钱包中接收后再扫描", len(pending))
	}
	for hash := range pending {
		add(hash)
	}

	// 2. 钱包已自动接收的转入，按时间倒序翻页直到早于最早的订单
	var head string
	for page := 0; page < nanoHistoryMaxPages; page++ {
		var hist struct {
			History []struct {
				Type           string `json:"type"`
				Subtype        string `json:"subtype"`
				Link           string `json:"link"`
				LocalTimestamp string `json:"local_timestamp"`
			} `json:"history"`
			Previous string `json:"previous"`
		}
		req := map[string]any{
			"action":  "account_history",
			"account": addr,
			"count":   cast.ToString(nanoHistoryPage),
			"raw":     "true",
		}
		if head != "" {
			req["head"] = head
		}
		if err := n.call(ctx, endpoint, req, &hist); err != nil {
			if strings.Contains(err.Error(), "Account not found") {
				break // 账户尚未开通，只可能有 receivable
			}

			return nil, err
		}

		var older bool
		for _, h := range hist.History {
			ts := cast.ToInt64(h.LocalTimestamp)
			if ts > 0 && time.Unix(ts, 0).Before(since) {
				older = true

				break
			}
			if h.Subtype == "receive" || h.Subtype == "open" {
				add(h.Link)
			}
		}
		if older || hist.Previous == "" || len(hist.History) < nanoHistoryPage {
			break
		}
		head = hist.Previous
	}

	if len(sends) == 0 {
		return nil, nil
	}

	// 3. 以 send 区块本身为准：确认状态、金额、发送方、时间
	var info struct {
		Blocks map[string]nanoBlockInfo `json:"blocks"`
	}
	if err := n.call(ctx, endpoint, map[string]any{
		"action":     "blocks_info",
		"hashes":     sends,
		"json_block": "true",
	}, &info); err != nil {
		return nil, err
	}

	var result = make([]transfer, 0, len(sends))
	for _, hash := range sends {
		b, ok := info.Blocks[hash]
		if !ok {
			continue
		}
		t, ok := nanoTransfer(hash, addr, b)
		if !ok {
			if b.Confirmed == "true" {
				n.seen.Store(hash, time.Now()) // 已确认却不合格（粉尘等），结论不会再变
			}

			continue // 未确认的 send 下次再查
		}
		if t.Timestamp.Before(since) {
			// 早于该地址所有待收订单，不可能匹配；记下来，避免每次扫描都重新查询、重复通知
			n.seen.Store(hash, time.Now())

			continue
		}
		result = append(result, t)
	}

	return result, nil
}

// nanoTransfer 把一个 send 区块转换成待匹配的转账；未确认、非发往 addr、粉尘或缺少时间戳的一律丢弃
func nanoTransfer(hash, addr string, b nanoBlockInfo) (transfer, bool) {
	if b.Confirmed != "true" || b.Subtype != "send" {
		return transfer{}, false
	}
	if utils.NanoNormalizeAddress(b.Contents.LinkAsAccount) != addr {
		return transfer{}, false
	}
	raw, ok := new(big.Int).SetString(b.Amount, 10)
	if !ok || raw.Cmp(nanoDustRaw) < 0 {
		return transfer{}, false
	}
	ts := cast.ToInt64(b.LocalTimestamp)
	if ts <= 0 {
		return transfer{}, false
	}

	return transfer{
		Network:     conf.Nano,
		TxHash:      hash,
		Amount:      decimal.NewFromBigInt(raw, conf.NanoXnoDecimals),
		FromAddress: utils.NanoNormalizeAddress(b.BlockAccount),
		RecvAddress: addr,
		Timestamp:   time.Unix(ts, 0),
		TradeType:   model.NanoXno,
		BlockNum:    cast.ToInt(b.Height),
	}, true
}

func (n *nano) call(ctx context.Context, endpoint string, req map[string]any, out any) error {
	body, err := json.Marshal(req)
	if err != nil {
		return err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := n.client.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, nanoMaxBody))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: http %d", req["action"], resp.StatusCode)
	}

	var rpcErr struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(data, &rpcErr) == nil && rpcErr.Error != "" {
		return errors.New(rpcErr.Error)
	}

	return json.Unmarshal(data, out)
}

func (n *nano) tradeConfirmHandle(context.Context) {
	// 入队前已要求 send 区块被节点确认，Nano 确认即最终，直接完成
	for _, order := range getConfirmingOrders([]model.TradeType{model.NanoXno}) {
		markFinalConfirmed(order)
	}
}
