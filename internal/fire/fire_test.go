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
	for _, rows := range []int{-3, 0, 1, 5, MinRows, 13, 14, MaxRows, 40} {
		g := Render(Frame{Size: 0.7, T: 12.3, Glow: 1}, rows)
		want := max(0, min(rows, MaxRows))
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
	if !reflect.DeepEqual(Render(f, MaxRows), Render(f, MaxRows)) {
		t.Fatal("the same frame should draw the same picture")
	}
}

func TestFireSizes(t *testing.T) {
	out := Render(Frame{Size: 0, T: 5}, MaxRows)
	if n := count(out, Flame); n != 0 {
		t.Fatalf("a fire that is out has %d flame cells", n)
	}
	if count(out, Wood) == 0 || count(out, Stone) == 0 {
		t.Fatal("the sticks and rocks should always show")
	}

	// Averaged over a few frames, a bigger fire has more flame.
	total := func(size float64) int {
		n := 0
		for i := 0; i < 20; i++ {
			n += count(Render(Frame{Size: size, T: float64(i) * 0.37}, MaxRows), Flame)
		}
		return n
	}
	small, big := total(0.22), total(1)
	if small == 0 || big <= small*2 {
		t.Fatalf("flame cells: small=%d big=%d", small, big)
	}
}

func TestBurstsThrowSparks(t *testing.T) {
	// With no flame, the only sparks are the burst's.
	f := Frame{Size: 0, T: 10.4, Bursts: []float64{10}}
	if n := count(Render(f, MaxRows), Spark); n == 0 {
		t.Fatal("a burst should throw sparks")
	}
	f.Bursts = nil
	if n := count(Render(f, MaxRows), Spark); n != 0 {
		t.Fatalf("no burst, yet %d sparks", n)
	}
}

func TestBurstsMakeTheFireFlare(t *testing.T) {
	f := Frame{Size: 0.5, T: 10.3, Seed: 3}
	calm := 0
	flared := 0
	for i := 0; i < 10; i++ {
		f.T = 10.3 + float64(i)*0.01
		f.Bursts = nil
		calm += count(Render(f, MaxRows), Flame)
		f.Bursts = []float64{10}
		flared += count(Render(f, MaxRows), Flame)
	}
	if flared <= calm {
		t.Fatalf("flame cells: calm=%d flared=%d", calm, flared)
	}
}

func TestFirelightFallsOnNearbyRocks(t *testing.T) {
	lit := Render(Frame{Size: 1, T: 4, Glow: 1}, MaxRows)
	cold := Render(Frame{Size: 0, T: 4}, MaxRows)
	brightest := func(g [][]Cell) (n uint8) {
		for _, row := range g {
			for _, c := range row {
				if c.Solid() {
					n = max(n, c.Light)
				}
			}
		}
		return n
	}
	if brightest(lit) == 0 {
		t.Error("a burning fire should light the rocks around it")
	}
	if brightest(cold) != 0 {
		t.Error("a cold fire pit should be unlit")
	}
}

func TestExtremeInputsDontPanic(t *testing.T) {
	for _, f := range []Frame{
		{Size: -1, T: -100},
		{Size: 5, T: 1e9, Smoke: 3, Glow: -2},
		{Size: 1, T: 0, Bursts: []float64{0, -1, 1e12}},
	} {
		Render(f, MaxRows)
	}
}
