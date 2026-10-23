// Package payos is a minimal client for the payOS payment-link API
// (https://payos.vn/docs/api/). Credentials come only from the environment and
// are never logged or returned.
//
// Signature rules, from the official documentation and the payOS Go SDK:
//   - create-link: HMAC-SHA256 (hex) over
//     "amount=..&cancelUrl=..&description=..&orderCode=..&returnUrl=.." with the checksum key;
//   - webhook / API response "data": keys sorted alphabetically, "key=value" joined by "&"
//     (null -> empty, no URL encoding), HMAC-SHA256 (hex) with the checksum key.
package payos

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
)

var ErrBadSignature = errors.New("payos: invalid signature")

func hmacHex(key, message string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

// SignPaymentRequest signs the five fields payOS requires for creating a link.
func SignPaymentRequest(checksumKey string, amount int64, cancelURL, description string, orderCode int64, returnURL string) string {
	return hmacHex(checksumKey, "amount="+strconv.FormatInt(amount, 10)+"&cancelUrl="+cancelURL+"&description="+description+"&orderCode="+strconv.FormatInt(orderCode, 10)+"&returnUrl="+returnURL)
}

// canonical renders a JSON object the way payOS signs it.
func canonical(raw json.RawMessage) (string, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil || object == nil {
		return "", ErrBadSignature
	}
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+scalar(object[key]))
	}
	return strings.Join(parts, "&"), nil
}

func scalar(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		if v == "null" || v == "undefined" {
			return ""
		}
		return v
	case bool:
		return strconv.FormatBool(v)
	case json.Number:
		f, err := strconv.ParseFloat(v.String(), 64)
		if err != nil {
			return v.String()
		}
		return strconv.FormatFloat(f, 'f', -1, 64)
	default:
		encoded, _ := json.Marshal(sortKeys(v)) // encoding/json already orders map keys
		return string(encoded)
	}
}

func sortKeys(value any) any {
	if list, ok := value.([]any); ok {
		for i := range list {
			list[i] = sortKeys(list[i])
		}
	}
	return value
}

// SignData signs a "data" object exactly as it appears on the wire.
func SignData(checksumKey string, rawData json.RawMessage) (string, error) {
	text, err := canonical(rawData)
	if err != nil {
		return "", err
	}
	return hmacHex(checksumKey, text), nil
}

// VerifyData compares signatures in constant time.
func VerifyData(checksumKey string, rawData json.RawMessage, signature string) error {
	want, err := SignData(checksumKey, rawData)
	if err != nil {
		return err
	}
	got, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(signature)))
	expected, _ := hex.DecodeString(want)
	if err != nil || len(got) != len(expected) || !hmac.Equal(got, expected) {
		return ErrBadSignature
	}
	return nil
}
