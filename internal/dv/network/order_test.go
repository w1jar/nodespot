package network

import "testing"

func TestOrder(t *testing.T) {
	type pkt struct {
		seq, idx int
		want     Step
	}
	for name, ps := range map[string][]pkt{
		"in order, over the wrap": {{254, 4, Step{}}, {255, 5, Step{}}, {0, 0, Step{}}, {1, 1, Step{}}},
		"one lost":                {{10, 1, Step{}}, {12, 3, Step{Lost: 1}}, {13, 4, Step{}}},
		"a superframe lost":       {{10, 1, Step{}}, {17, 2, Step{Lost: 6}}, {18, 3, Step{}}},
		"ten lost, over the wrap": {{250, 0, Step{}}, {5, 5, Step{Lost: 10}}},
		"overtaken":               {{10, 1, Step{}}, {12, 3, Step{Lost: 1}}, {11, 2, Step{Stale: true}}, {13, 4, Step{}}},
		"twice":                   {{10, 1, Step{}}, {10, 1, Step{Stale: true}}, {11, 2, Step{}}},
		// Not numbered at all, or one counter for both timeslots: no loss is made up.
		"number stands still":         {{0, 1, Step{}}, {0, 2, Step{}}, {0, 3, Step{}}, {0, 5, Step{Jump: true}}},
		"counts by two":               {{10, 1, Step{}}, {12, 2, Step{}}, {14, 3, Step{}}},
		"lost before it was numbered": {{10, 1, Step{}}, {11, 4, Step{Jump: true}}, {12, 5, Step{}}},
		"too long":                    {{10, 1, Step{}}, {30, 3, Step{Jump: true}}, {31, 4, Step{}}},
	} {
		var o Order
		for i, p := range ps {
			if got := o.Next(p.seq, 256, p.idx, 6); got != p.want {
				t.Errorf("%s: packet %d (%d, %d): %+v, want %+v", name, i, p.seq, p.idx, got, p.want)
			}
		}
	}
	// A packet with an unreadable voice number does not hide the next loss.
	var o Order
	o.Next(10, 128, 6, 7)
	o.Skip(11, 128, 7)
	if s := o.Next(12, 128, 1, 7); s != (Step{}) {
		t.Errorf("after a skip: %+v", s)
	}
	o.Skip(13, 128, 7)
	if s := o.Next(15, 128, 4, 7); s.Lost != 1 {
		t.Errorf("lost after a skip: %+v", s)
	}
}
