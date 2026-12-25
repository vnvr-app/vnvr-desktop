package main

import "testing"

func TestShort(t *testing.T) {
	for in, want := range map[string]string{
		"Hangzhou Hikvision Digital Technology Co.,Ltd.": "Hikvision",
		"Zhejiang Dahua Technology Co., Ltd.":            "Dahua",
		"Zhejiang Uniview Technologies Co.,Ltd.":         "Uniview",
		"TP-LINK TECHNOLOGIES CO.,LTD.":                  "TP-LINK",
		"Espressif Inc.":                                 "Espressif",
		"Apple, Inc.":                                    "Apple",
		"Samsung Electronics Co.,Ltd":                    "Samsung",
		"Xiaomi Communications Co Ltd":                   "Xiaomi",
		"Intel Corporate":                                "Intel Corporate",
		"Raspberry Pi Trading Ltd":                       "Raspberry Pi Trading",
		"Cisco Systems, Inc":                             "Cisco",
		"HUAWEI TECHNOLOGIES CO.,LTD":                    "HUAWEI",
		"Shenzhen Bilian Electronic Co.，Ltd":             "Bilian",
		"Axis Communications AB":                         "Axis",
		"Tuya Smart Inc.":                                "Tuya Smart",
		"ASUSTek COMPUTER INC.":                          "ASUSTek COMPUTER",
	} {
		if got := Short(in); got != want {
			t.Errorf("Short(%q) = %q, want %q", in, got, want)
		}
	}
}
