package terminal

import (
	"bytes"
	"io"
	"strings"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

// NormalizeEncoding returns "gbk" or "utf-8" (default).
func NormalizeEncoding(enc string) string {
	if strings.EqualFold(strings.TrimSpace(enc), "gbk") {
		return "gbk"
	}
	return "utf-8"
}

// DecodeFromDevice converts device bytes (UTF-8 or GBK) to UTF-8 for xterm.js.
func DecodeFromDevice(encoding string, data []byte) []byte {
	if encoding != "gbk" || len(data) == 0 {
		return data
	}
	r := transform.NewReader(bytes.NewReader(data), simplifiedchinese.GBK.NewDecoder())
	out, err := io.ReadAll(r)
	if err != nil {
		return data
	}
	return out
}

// EncodeToDevice converts UTF-8 client input to the device's expected encoding.
func EncodeToDevice(encoding string, data []byte) []byte {
	if encoding != "gbk" || len(data) == 0 {
		return data
	}
	r := transform.NewReader(bytes.NewReader(data), simplifiedchinese.GBK.NewEncoder())
	out, err := io.ReadAll(r)
	if err != nil {
		return data
	}
	return out
}

