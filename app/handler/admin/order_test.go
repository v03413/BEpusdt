package admin

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/v03413/bepusdt/app/model"
	"github.com/v03413/bepusdt/app/notifier"
	"gorm.io/gorm"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestPaidSendsSuccessWithConfirmationTime(t *testing.T) {
	oldTime := time.Now().Add(-time.Hour)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{NowFunc: func() time.Time { return oldTime }})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&model.Order{}, &model.Conf{}); err != nil {
		t.Fatal(err)
	}
	settings := []model.Conf{
		{K: model.NotifierChannel, V: notifier.ChannelTelegram},
		{K: model.NotifierParams, V: `{"bot_token":"test","chat_id":1}`},
	}
	if err := db.Create(&settings).Error; err != nil {
		t.Fatal(err)
	}
	order := model.Order{
		TradeId: "test-order", TradeType: model.TronTrx, Status: model.OrderStatusWaiting,
		ApiType: model.OrderApiTypeEpay, NotifyUrl: "http://localhost/callback",
		ConfirmedAt: &oldTime,
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}

	messages := make(chan string, 1)
	callback := make(chan struct{}, 1)
	originalDB, originalTransport := model.Db, http.DefaultTransport
	model.Db = db
	http.DefaultTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch path.Base(req.URL.Path) {
		case "callback":
			callback <- struct{}{}
			return nil, errors.New("test callback unavailable")
		case "sendMessage":
			if err := req.ParseMultipartForm(1 << 20); err != nil {
				return nil, err
			}
			messages <- req.FormValue("text")
		case "getMe":
		default:
			return nil, errors.New("unexpected request")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":{}}`))}, nil
	})
	t.Cleanup(func() { model.Db, http.DefaultTransport = originalDB, originalTransport })

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"id":1,"ref_hash":"test-hash"}`))
	Order{}.Paid(ctx)

	select {
	case <-callback:
	case <-time.After(5 * time.Second):
		t.Fatal("未触发商户回调")
	}

	var saved model.Order
	if err := db.First(&saved, order.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Status != model.OrderStatusSuccess || saved.RefHash != "test-hash" {
		t.Fatalf("订单状态或交易哈希错误：状态=%d，哈希=%q", saved.Status, saved.RefHash)
	}
	select {
	case message := <-messages:
		want := "支付时间：" + saved.ConfirmedAt.Local().Format(time.DateTime)
		if !strings.Contains(message, want) {
			t.Errorf("成功通知缺少本次补单时间 %q", want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("未收到订单成功通知")
	}
}
