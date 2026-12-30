package epusdt

import (
	"bytes"
	"html/template"
	"testing"
	"time"

	"github.com/v03413/bepusdt/app/model"
	"github.com/v03413/bepusdt/static"
)

func TestCheckoutWalletHelp(t *testing.T) {
	view, err := template.ParseFS(static.Checkout, "checkout/official/views/checkout.html")
	if err != nil {
		t.Fatal(err)
	}
	waiting := model.Order{Status: model.OrderStatusWaiting, ExpiredAt: time.Now().Add(time.Hour)}
	selected, assigned, paid, expired := waiting, waiting, waiting, waiting
	selected.TradeType = model.UsdcSolana
	assigned.Address = "already-assigned"
	paid.Status = model.OrderStatusSuccess
	expired.ExpiredAt = time.Now().Add(-time.Minute)
	for _, tc := range []struct {
		name, provider string
		order          model.Order
		want           bool
	}{
		{"default", "", waiting, false},
		{"unknown provider", "example", waiting, false},
		{"before selection", "bitpont", waiting, true},
		{"selected", "bitpont", selected, false},
		{"assigned", "bitpont", assigned, false},
		{"paid", "bitpont", paid, false},
		{"expired", "bitpont", expired, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CHECKOUT_WALLET_HELP", tc.provider)
			var page bytes.Buffer
			if err := view.Execute(&page, map[string]bool{"wallet_help": showWalletHelp(tc.order)}); err != nil {
				t.Fatal(err)
			}
			if got := bytes.Contains(page.Bytes(), []byte("www.bitpont.com/")); got != tc.want {
				t.Fatalf("wallet links present = %v, want %v", got, tc.want)
			}
			for _, fragment := range []string{
				`data-network="tron" data-currency="USDT" hidden`,
				`https://www.bitpont.com/swap/tron/trx/usdt/" target="_blank" rel="noopener noreferrer"`,
				`data-network="solana" data-currency="USDC" hidden`,
				`data-network="arbitrum" data-currency="USDC" hidden`,
			} {
				if got := bytes.Contains(page.Bytes(), []byte(fragment)); got != tc.want {
					t.Fatalf("fragment %q present = %v, want %v", fragment, got, tc.want)
				}
			}
		})
	}
}
