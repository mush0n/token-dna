package bsc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type rpc string

func (url rpc) call(ctx context.Context, method string, params []any, out any) error {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req, e := http.NewRequestWithContext(ctx, "POST", string(url), bytes.NewReader(body))
	if e != nil {
		return errors.New("invalid BSC_RPC_URL")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, e := http.DefaultClient.Do(req)
	if e != nil {
		return fmt.Errorf("%s unavailable", method)
	}
	defer resp.Body.Close()
	var msg struct {
		Result json.RawMessage
		Error  json.RawMessage
		ID     int
	}
	limit := int64(1 << 20)
	if method == "eth_getLogs" {
		limit = 32 << 20
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s HTTP %d", method, resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, limit)).Decode(&msg) != nil || msg.ID != 1 || len(msg.Error) > 0 || string(msg.Result) == "null" || json.Unmarshal(msg.Result, out) != nil {
		return fmt.Errorf("%s failed", method)
	}
	return nil
}
func (url rpc) readAddress(ctx context.Context, target, data, block string) (string, error) {
	var word string
	if err := url.call(ctx, "eth_call", []any{map[string]string{"to": target, "data": data}, block}, &word); err != nil {
		return "", err
	}
	if !hashRE.MatchString(word) || word[2:26] != strings.Repeat("0", 24) {
		return "", errors.New("invalid ABI address")
	}
	return "0x" + strings.ToLower(word[26:]), nil
}
