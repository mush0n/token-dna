package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Each scenario is a single ordered path supplied by a local test harness.
// Subject binds the same actor, ledger or fee across observations.
type Observation struct {
	Action, Subject string
	Amount          uint64
	Value           string `json:"Value,omitempty"`
	Line            int
}
type Replay struct {
	Version int
	Paths   [][]Observation
}
type Finding struct {
	ID, Status, Activation string
	Evidence               []Observation `json:"Evidence,omitempty"`
}
type Result struct {
	Version      string
	Snapshot     *Snapshot `json:"Snapshot,omitempty"`
	Source       *Report   `json:"Source,omitempty"`
	ReplaySHA256 string    `json:"ReplaySHA256,omitempty"`
	Findings     []Finding
	Fingerprint  string
}
type pattern struct {
	id, sequence string
	valid        func([]Observation) bool
}

func poolAmounts(p []Observation) bool {
	return p[0].Amount == p[4].Amount && p[1].Amount > 0 && p[1].Amount == p[2].Amount && p[4].Amount > 0 && p[4].Amount == p[5].Amount
}

var patterns = []pattern{
	{"POOL_BURN_ON_SELL", "sell pool_debit burn_credit sync seller_debit pool_credit", poolAmounts},
	{"UNBOUNDED_TAX", "authorized_fee_write aggregate_cap_absent transfer_fee_read", func(p []Observation) bool { return p[0].Amount == p[2].Amount && p[0].Amount > 10000 }},
	{"SELL_RESTRICTION", "sell policy_guard policy_revert", func(p []Observation) bool { return p[1].Value == "denied" && p[2].Value == p[1].Value }},
	{"ASSET_WITHDRAW_PRIVILEGE", "external_entry role_check contract_asset_out", func(p []Observation) bool { return p[1].Value == "allowed" && p[2].Amount > 0 }},
	{"DEPLOYER_APPROVAL", "constructor spender contract_approval", func(p []Observation) bool {
		return p[0].Value != "" && p[0].Value == p[1].Value && p[2].Value == "0x"+strings.Repeat("f", 64)
	}},
	{"CUSTOM_LP_ACCOUNTING", "add_lp_ledger_credit remove_lp_ledger_check pair_transfer_gate", func(p []Observation) bool {
		return p[0].Amount > 0 && p[1].Amount == p[0].Amount && p[2].Value == "ledger_required"
	}},
	{"PERSISTENT_PRIVILEGE", "role_granted owner_renounced role_action_succeeded", func(p []Observation) bool {
		return p[0].Value != "" && p[2].Value == p[0].Value && p[1].Value == "zero"
	}},
	{"LP_DIVIDEND", "fee_collected swap_to_stable threshold lp_balance_read stable_payout", func(p []Observation) bool {
		return p[0].Amount > 0 && p[1].Amount >= p[2].Amount && p[3].Amount > 0 && p[4].Amount > 0 && p[4].Amount <= p[1].Amount
	}},
}

func evaluatePaths(paths [][]Observation, src *Report, s *Snapshot) Result {
	r := Result{Version: "1", Source: src, Snapshot: s}
	for i, rule := range patterns {
		f := Finding{ID: rule.id, Status: "UNKNOWN", Activation: "UNKNOWN"}
		actions := strings.Fields(rule.sequence)
		for _, p := range paths {
			if len(p) != len(actions) {
				continue
			}
			match := true
			for j, o := range p {
				if o.Action != actions[j] || o.Subject == "" || o.Subject != p[0].Subject || o.Line <= 0 {
					match = false
					break
				}
			}
			if match && (rule.valid == nil || rule.valid(p)) {
				f.Status = "DETECTED"
				f.Evidence = p
				break
			}
		}
		if i == 0 && src != nil && src.Status == "DETECTED" {
			f.Status = "DETECTED"
		}
		r.Findings = append(r.Findings, f)
		if f.Status == "DETECTED" {
			r.Fingerprint += "1"
		} else {
			r.Fingerprint += "?"
		}
	}
	return r
}
func replay(data []byte) (Result, error) {
	var input Replay
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || input.Version != 1 || len(input.Paths) == 0 {
		return Result{}, errors.New("invalid v1 replay")
	}
	r := evaluatePaths(input.Paths, nil, nil)
	r.ReplaySHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	return r, nil
}
