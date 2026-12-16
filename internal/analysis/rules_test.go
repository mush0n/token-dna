package analysis

import (
	"encoding/json"
	"os"
	"testing"
)

func TestReplay(t *testing.T) {
	data, e := os.ReadFile("../../fixtures/replay.json")
	if e != nil {
		t.Fatal(e)
	}
	r, e := ReplayJSON(data)
	if e != nil || r.Fingerprint != "11111111" {
		t.Fatalf("%+v %v", r, e)
	}
	for _, f := range r.Findings {
		t.Run(f.ID, func(t *testing.T) {
			p := append([]Observation(nil), f.Evidence...)
			if len(p) == 0 || f.Activation != "UNKNOWN" {
				t.Fatal(f)
			}
			check := func(paths [][]Observation) {
				if Evaluate(paths, nil).Fingerprint != "????????" {
					t.Fatal("unexpected match")
				}
			}
			check([][]Observation{p[:1], p[1:]})
			p[0].Subject = "unrelated"
			check([][]Observation{p})
			p[0].Subject = p[1].Subject
			p[0], p[1] = p[1], p[0]
			check([][]Observation{p})
		})
	}
	for _, v := range []string{"{}", "null", string(data) + "{}"} {
		if _, e := ReplayJSON([]byte(v)); e == nil {
			t.Fatal("accepted invalid replay")
		}
	}
}
func TestNearMisses(t *testing.T) {
	data, err := os.ReadFile("../../fixtures/replay.json")
	if err != nil {
		t.Fatal(err)
	}
	var input Replay
	if err := json.Unmarshal(data, &input); err != nil {
		t.Fatal(err)
	}
	p := input.Paths
	p[0][2].Amount++ // mismatched burn
	p[1][1].Action = "aggregate_cap_present"
	p[2][2].Value = "slippage"
	p[3][1].Value = "denied"
	p[4][1].Value = "router"
	p[5][2].Value = "staking_only"
	p[6][2].Value = "another_role"
	p[7][3].Amount = 0
	if r := Evaluate(p, nil); r.Fingerprint != "????????" {
		t.Fatal(r)
	}
}
