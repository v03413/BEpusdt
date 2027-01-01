package utils

import "testing"

func TestIsValidNanoAddress(t *testing.T) {
	valid := []string{
		"nano_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3",
		"xrb_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3",
		"nano_1111111111111111111111111111111111111111111111111111hifc8npp",
	}
	for _, a := range valid {
		if !IsValidNanoAddress(a) {
			t.Errorf("%s should be valid", a)
		}
	}

	invalid := []string{
		"",
		"nano_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr4", // 校验和错误
		"nano_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr",  // 长度不足
		"nano_2t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3", // 首位只能是 1 或 3
		"nano_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuoh03", // 0 不在字母表
		"NANO_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3",
		"0x0000000000000000000000000000000000000000",
	}
	for _, a := range invalid {
		if IsValidNanoAddress(a) {
			t.Errorf("%s should be invalid", a)
		}
	}
}

func TestNanoNormalizeAddress(t *testing.T) {
	a := "xrb_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3"
	if got := NanoNormalizeAddress(a); got != "nano_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3" {
		t.Fatalf("got %s", got)
	}
}
