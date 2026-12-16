package indexer

import (
	"strings"
	"testing"

	"github.com/mush0n/token-dna/internal/discovery"
)

func TestContiguousRanges(t *testing.T) {
	h := "0x" + strings.Repeat("1", 64)
	cp, err := advance(Checkpoint{}, DeployBlock, DeployBlock+9, h, nil)
	if err != nil || cp.Next != DeployBlock+10 || cp.Ordinal != 0 {
		t.Fatal(cp, err)
	}
	first := discovery.Created{Block: cp.Next, Hash: h, Ordinal: 1}
	next, err := advance(cp, cp.Next, cp.Next, h, []discovery.Created{first})
	if err != nil || next.Ordinal != 1 || next.Next != cp.Next+1 {
		t.Fatal(next, err)
	}
	for _, r := range []discovery.Created{
		{Block: next.Next, Hash: h, Ordinal: 1},
		{Block: next.Next, Hash: h, Ordinal: 3},
		{Block: next.Next - 1, Hash: h, Ordinal: 2},
		{Block: next.Next, Hash: "0x" + strings.Repeat("2", 64), Ordinal: 2},
	} {
		if _, err := advance(next, next.Next, next.Next, h, []discovery.Created{r}); err == nil {
			t.Fatal("accepted invalid batch", r)
		}
	}
}
