package discovery

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestScan(t *testing.T) {
	factory := "0x" + strings.Repeat("a", 40)
	token := "0x" + strings.Repeat("4", 40)
	addr := func(n string) string { return "0x" + strings.Repeat("0", 24) + strings.Repeat(n, 40) }
	for _, mode := range []string{"both", "gap", "removed", "unavailable", "wrongFactory", "split"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			call := func(ctx context.Context, method string, params []any, out any) error {
				calls++
				filter := params[0].(map[string]any)
				topics := filter["topics"].([]any)
				if method != "eth_getLogs" || filter["address"] != factory || topics[0] != signature {
					t.Fatal(filter)
				}
				if mode == "unavailable" || mode == "gap" && topics[1] == nil || mode == "split" && filter["fromBlock"] == "0x2" && filter["toBlock"] == "0x7d1" {
					return errors.New("range refused")
				}
				if filter["toBlock"] != "0x7d1" {
					return nil
				}
				row := logEntry{Address: factory, BlockNumber: "0x7d1", Topics: []string{signature, addr("4"), addr("5")}, Data: addr("6") + fmt.Sprintf("%064x", 2)}
				if topics[1] == nil {
					if topics[2] != addr("4") {
						t.Fatal(topics)
					}
					row.Topics = []string{signature, addr("3"), addr("4")}
					row.Data = addr("7") + fmt.Sprintf("%064x", 1)
				} else if topics[1] != addr("4") || topics[2] != nil {
					t.Fatal(topics)
				}
				row.Removed = mode == "removed"
				if mode == "wrongFactory" {
					row.Address = token
				}
				*out.(*[]logEntry) = []logEntry{row, row}
				return nil
			}
			events, c := Scan(context.Background(), call, factory, token, 1, 2001)
			switch mode {
			case "both", "split":
				if c.Status != "WINDOW_SCANNED" || len(events) != 2 || events[0].Quote != "0x"+strings.Repeat("3", 40) || events[1].Pair != "0x"+strings.Repeat("6", 40) {
					t.Fatal(events, c)
				}
				if mode == "split" && calls != 8 {
					t.Fatal(calls)
				}
			case "gap":
				if c.Status != "PARTIAL" || len(events) != 1 {
					t.Fatal(c)
				}
			case "removed":
				if c.Status != "WINDOW_SCANNED" || c.Found != 0 {
					t.Fatal(c)
				}
			default:
				if c.Status != "UNAVAILABLE" || len(events) != 0 {
					t.Fatal(c)
				}
			}
		})
	}
}
