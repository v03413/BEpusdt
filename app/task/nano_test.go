package task

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/v03413/bepusdt/app/model"
)

const (
	nanoTestAddr  = "nano_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3"
	nanoTestPayer = "nano_1111111111111111111111111111111111111111111111111111hifc8npp"
)

type nanoTestSend struct {
	Hash      string
	Raw       string
	To        string
	Confirmed bool
	At        time.Time
	Received  bool // true 表示钱包已接收，出现在 account_history；否则在 receivable
}

// 假节点：只回答 receivable / account_history / blocks_info
func nanoTestNode(t *testing.T, sends []nanoTestSend, opened bool) *httptest.Server {
	t.Helper()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/notify" {
			_, _ = w.Write([]byte("ok"))

			return
		}

		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req["action"] {
		case "block_count":
			_, _ = w.Write([]byte(`{"count": "220000000", "unchecked": "0", "cemented": "219999990"}`))
		case "receivable":
			blocks := map[string]string{}
			threshold, _ := new(big.Int).SetString(fmt.Sprint(req["threshold"]), 10)
			for _, s := range sends {
				raw, _ := new(big.Int).SetString(s.Raw, 10)
				if !s.Received && s.To == req["account"] && (threshold == nil || raw.Cmp(threshold) >= 0) {
					blocks[s.Hash] = s.Raw
				}
			}
			if len(blocks) == 0 {
				_, _ = w.Write([]byte(`{"blocks": ""}`))

				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"blocks": blocks})
		case "account_history":
			if !opened {
				_, _ = w.Write([]byte(`{"error": "Account not found"}`))

				return
			}
			var history []map[string]string
			for _, s := range sends {
				if s.Received && s.To == req["account"] {
					history = append(history, map[string]string{
						"type": "state", "subtype": "receive", "account": nanoTestPayer,
						"amount": s.Raw, "hash": strings.Repeat("F", 64), "link": s.Hash,
						"local_timestamp": fmt.Sprint(s.At.Add(time.Minute).Unix()), "confirmed": "true",
					})
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"account": req["account"], "history": history})
		case "blocks_info":
			blocks := map[string]any{}
			for _, h := range req["hashes"].([]any) {
				for _, s := range sends {
					if s.Hash != h {
						continue
					}
					blocks[s.Hash] = map[string]any{
						"block_account":   nanoTestPayer,
						"amount":          s.Raw,
						"height":          "7",
						"local_timestamp": fmt.Sprint(s.At.Unix()),
						"confirmed":       fmt.Sprint(s.Confirmed),
						"subtype":         "send",
						"contents":        map[string]string{"link_as_account": s.To},
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"blocks": blocks})
		default:
			t.Errorf("unexpected action %v", req["action"])
		}
	}))
}

func nanoHash(c string) string {
	return strings.Repeat(c, 64)
}

func TestNanoIncomingKeepsOnlyConfirmedSendsToUs(t *testing.T) {
	now := time.Now()
	sends := []nanoTestSend{
		{Hash: nanoHash("A"), Raw: "1234000000000000000000000000000", To: nanoTestAddr, Confirmed: true, At: now},
		{Hash: nanoHash("B"), Raw: "2000000000000000000000000000000", To: nanoTestAddr, Confirmed: false, At: now},
		{Hash: nanoHash("C"), Raw: "100", To: nanoTestAddr, Confirmed: true, At: now},
		{Hash: nanoHash("D"), Raw: "500000000000000000000000000000", To: nanoTestAddr, Confirmed: true, At: now, Received: true},
	}
	srv := nanoTestNode(t, sends, true)
	defer srv.Close()

	got, err := newNano().incoming(t.Context(), srv.URL, nanoTestAddr, now.Add(-time.Hour), nanoDustRaw)
	if err != nil {
		t.Fatal(err)
	}

	amounts := map[string]string{}
	for _, tr := range got {
		amounts[tr.TxHash] = tr.Amount.String()
		if tr.TradeType != model.NanoXno || tr.RecvAddress != nanoTestAddr || tr.FromAddress != nanoTestPayer {
			t.Fatalf("bad transfer %+v", tr)
		}
	}
	want := map[string]string{nanoHash("A"): "1.234", nanoHash("D"): "0.5"}
	if fmt.Sprint(amounts) != fmt.Sprint(want) {
		t.Fatalf("got %v, want %v (unconfirmed and dust must be dropped)", amounts, want)
	}
}

func TestNanoIncomingUnopenedAccount(t *testing.T) {
	now := time.Now()
	srv := nanoTestNode(t, []nanoTestSend{
		{Hash: nanoHash("A"), Raw: "1000000000000000000000000000000", To: nanoTestAddr, Confirmed: true, At: now},
	}, false)
	defer srv.Close()

	got, err := newNano().incoming(t.Context(), srv.URL, nanoTestAddr, now.Add(-time.Hour), nanoDustRaw)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Amount.String() != "1" {
		t.Fatalf("got %+v", got)
	}
}

func TestNanoRPCErrorIsReturned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error": "Bad account number"}`))
	}))
	defer srv.Close()

	if _, err := newNano().incoming(t.Context(), srv.URL, nanoTestAddr, time.Now(), nanoDustRaw); err == nil || !strings.Contains(err.Error(), "Bad account number") {
		t.Fatalf("err = %v", err)
	}
}

func TestNanoScanPaysOrderOnce(t *testing.T) {
	now := time.Now()
	sends := []nanoTestSend{
		{Hash: nanoHash("A"), Raw: "1234000000000000000000000000000", To: nanoTestAddr, Confirmed: true, At: now},
		{Hash: nanoHash("E"), Raw: "10000000000000000000000000000", To: nanoTestAddr, Confirmed: true, At: now}, // 0.01 XNO，低于订单金额，不会被取回
	}
	srv := nanoTestNode(t, sends, true)
	defer srv.Close()
	initTaskTestEnv(t, map[model.ConfKey]string{model.RpcEndpointNano: srv.URL})

	order := createTestOrder(t, model.Order{
		OrderId:   "merchant-nano-1",
		TradeId:   "trade-nano-1",
		TradeType: model.NanoXno,
		Rate:      "0.20",
		Amount:    "1.234",
		Money:     "0.25",
		Address:   nanoTestAddr,
		Status:    model.OrderStatusWaiting,
		ApiType:   model.OrderApiTypeEpusdt,
		NotifyUrl: srv.URL + "/notify",
		ExpiredAt: now.Add(10 * time.Minute),
	}, now.Add(-time.Minute))

	n := newNano()
	n.scan(t.Context())
	first := drainTransferQueue()
	n.scan(t.Context())
	second := drainTransferQueue()
	if len(first) != 1 || len(second) != 0 {
		t.Fatalf("queued %d then %d transfers, want 1 then 0", len(first), len(second))
	}

	tr := first[0]
	var matched *model.Order
	for _, o := range getReceivableOrders()[tr.RecvAddress+string(tr.TradeType)] {
		if orderTransferMatch(o, tr) {
			matched = &o

			break
		}
	}
	if matched == nil {
		t.Fatalf("transfer %+v did not match order", tr)
	}
	if err := matched.MarkConfirming(tr.BlockNum, tr.FromAddress, tr.TxHash, tr.Timestamp, tr.Amount); err != nil {
		t.Fatal(err)
	}

	n.tradeConfirmHandle(t.Context())
	got := getTestOrder(t, order.TradeId)
	if got.Status != model.OrderStatusSuccess || got.RefHash != nanoHash("A") {
		t.Fatalf("status %d ref %s", got.Status, got.RefHash)
	}
	waitOrderNotified(t, order.TradeId)
}

func TestNanoThresholdFollowsOrderAmount(t *testing.T) {
	atom := decimal.RequireFromString("0.001")
	if got := nanoThreshold(model.Order{Amount: "1.234"}, atom).String(); got != "1233000000000000000000000000000" {
		t.Fatalf("threshold = %s", got)
	}
	if got := nanoThreshold(model.Order{Amount: "1.234", AddressLocked: true}, atom); got.Cmp(nanoDustRaw) != 0 {
		t.Fatalf("locked address threshold = %s, want dust floor", got)
	}
	if got := nanoThreshold(model.Order{Amount: "0.0005"}, atom); got.Cmp(nanoDustRaw) != 0 {
		t.Fatalf("small order threshold = %s, want dust floor", got)
	}
}

func TestNanoIncomingDropsSendsOlderThanOrders(t *testing.T) {
	now := time.Now()
	sends := []nanoTestSend{
		{Hash: nanoHash("A"), Raw: "1000000000000000000000000000000", To: nanoTestAddr, Confirmed: true, At: now.AddDate(-1, 0, 0)},
		{Hash: nanoHash("B"), Raw: "2000000000000000000000000000000", To: nanoTestAddr, Confirmed: true, At: now},
	}
	var infoCalls int
	node := nanoTestNode(t, sends, true)
	defer node.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "blocks_info") {
			infoCalls++
			if infoCalls > 1 && strings.Contains(string(body), nanoHash("A")) {
				t.Errorf("old send queried again: %s", body)
			}
		}
		resp, err := http.Post(node.URL, "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		_, _ = io.Copy(w, resp.Body)
	}))
	defer srv.Close()

	n := newNano()
	for i := 0; i < 2; i++ {
		got, err := n.incoming(t.Context(), srv.URL, nanoTestAddr, now.Add(-time.Hour), nanoDustRaw)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 && (len(got) != 1 || got[0].TxHash != nanoHash("B")) {
			t.Fatalf("got %+v, want only the send after the order", got)
		}
	}
}

func TestNanoIncomingFullReceivablePageIsAnError(t *testing.T) {
	now := time.Now()
	sends := make([]nanoTestSend, 0, nanoReceivableCount)
	for i := 0; i < nanoReceivableCount; i++ {
		sends = append(sends, nanoTestSend{Hash: fmt.Sprintf("%064X", i+1), Raw: "1000000000000000000000000000000", To: nanoTestAddr, Confirmed: true, At: now})
	}
	srv := nanoTestNode(t, sends, true)
	defer srv.Close()

	if _, err := newNano().incoming(t.Context(), srv.URL, nanoTestAddr, now.Add(-time.Hour), nanoDustRaw); err == nil {
		t.Fatal("a full receivable page must be reported, not treated as complete")
	}
}
