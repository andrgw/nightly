package fire

import (
	"reflect"
	"testing"
)

func count(g [][]Cell, k Kind) int {
	n := 0
	for _, row := range g {
		for _, c := range row {
			if c.Kind == k {
				n++
			}
		}
	}
	return n
}

func TestRenderShape(t *testing.T) {
	for _, rows := range []int{-3, 0, 1, 5, MaxFlameRows, 40} {
		g := Render(Frame{Size: 0.7, T: 12.3, Glow: 1}, rows)
		want := max(0, min(rows, MaxFlameRows)) + BaseRows
		if len(g) != want {
			t.Fatalf("rows=%d: got %d rows, want %d", rows, len(g), want)
		}
		for i, row := range g {
			if len(row) != Width {
				t.Fatalf("rows=%d: row %d is %d wide", rows, i, len(row))
			}
		}
	}
}

func TestRenderIsDeterministic(t *testing.T) {
	f := Frame{Size: 0.8, T: 3.7, Seed: 42, Bursts: []float64{3}, Glow: 1}
	if !reflect.DeepEqual(Render(f, MaxFlameRows), Render(f, MaxFlameRows)) {
		t.Fatal("the same frame should draw the same picture")
	}
}

func TestFireSizes(t *testing.T) {
	out := Render(Frame{Size: 0, T: 5}, MaxFlameRows)
	if n := count(out, Flame); n != 0 {
		t.Fatalf("a fire that is out has %d flame cells", n)
	}
	if count(out, Log) == 0 {
		t.Fatal("the logs should always show")
	}

	// Averaged over a few frames, a bigger fire has more flame.
	total := func(size float64) int {
		n := 0
		for i := 0; i < 20; i++ {
			n += count(Render(Frame{Size: size, T: float64(i) * 0.37}, MaxFlameRows), Flame)
		}
		return n
	}
	small, big := total(0.22), total(1)
	if small == 0 || big <= small*2 {
		t.Fatalf("flame cells: small=%d big=%d", small, big)
	}
}

func TestBurstsThrowSparks(t *testing.T) {
	f := Frame{Size: 0.5, T: 10.4, Bursts: []float64{10}}
	with := count(Render(f, MaxFlameRows), Spark)
	f.Bursts = nil
	without := count(Render(f, MaxFlameRows), Spark)
	if with <= without {
		t.Fatalf("burst sparks: with=%d without=%d", with, without)
	}
}

func TestExtremeInputsDontPanic(t *testing.T) {
	for _, f := range []Frame{
		{Size: -1, T: -100},
		{Size: 5, T: 1e9, Smoke: 3, Glow: -2},
		{Size: 1, T: 0, Bursts: []float64{0, -1, 1e12}},
	} {
		Render(f, MaxFlameRows)
	}
}
