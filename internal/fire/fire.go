// Package fire draws an animated ASCII campfire.
//
// Rendering is a pure function of a Frame: the same size, time and seed
// always give the same picture. Nothing is kept between frames, which keeps
// the renderer easy to test and lets the same code draw anyone's fire.
package fire

import "math"

// Kind says what a cell is, so the caller can color it.
type Kind uint8

const (
	Empty Kind = iota
	Flame
	Spark
	Log
	LogShade
	Ember
	Smoke
)

// Cell is one character of the picture.
type Cell struct {
	Ch   rune
	Kind Kind
	// Heat runs from 1 (coolest) to MaxHeat (hottest) for Flame, Spark and
	// Ember cells. It is 0 for everything else.
	Heat uint8
}

const (
	// Width is the picture's width in columns. It never changes, so the
	// layout around the fire stays put while the fire grows.
	Width = 27
	// MaxFlameRows is the tallest the flame area gets.
	MaxFlameRows = 11
	// BaseRows is the height of the log pile under the flames.
	BaseRows = 2
	// MaxHeat is the hottest heat level.
	MaxHeat = 8
)

// Frame describes one moment of the fire.
type Frame struct {
	// Size is how big the fire is, from 0 (out) to 1 (roaring). Callers
	// should ease it over time so growth and ignition look smooth.
	Size float64
	// T is the animation clock in seconds. It drives flicker, sway and
	// sparks.
	T float64
	// Seed varies the fire's character, so two fires never flicker in sync.
	Seed uint32
	// Bursts are animation times at which a shower of sparks went up, for
	// example when a task was finished.
	Bursts []float64
	// Smoke is how much smoke rises from a fire that was just put out,
	// from 0 to 1.
	Smoke float64
	// Glow is how brightly the embers in the logs shine, from 0 to 1.
	Glow float64
}

// Render draws the frame. flameRows is the height available for flames
// (clamped to 0..MaxFlameRows); the log pile adds BaseRows below it. Every
// returned row is exactly Width cells.
func Render(f Frame, flameRows int) [][]Cell {
	flameRows = max(0, min(flameRows, MaxFlameRows))
	g := newGrid(flameRows+BaseRows, Width)
	s := clamp(f.Size, 0, 1)

	drawBase(g, flameRows, f)
	if flameRows > 0 {
		drawSmoke(g, flameRows, f)
		drawFlame(g, flameRows, f, s)
		drawSparks(g, flameRows, f, s)
		drawBursts(g, flameRows, f, s)
	}
	return g
}

type grid [][]Cell

func newGrid(rows, cols int) grid {
	g := make(grid, rows)
	for i := range g {
		g[i] = make([]Cell, cols)
		for j := range g[i] {
			g[i][j] = Cell{Ch: ' '}
		}
	}
	return g
}

func (g grid) inside(row, col int) bool {
	return row >= 0 && row < len(g) && col >= 0 && col < len(g[row])
}

func (g grid) setIfEmpty(row, col int, c Cell) {
	if g.inside(row, col) && g[row][col].Kind == Empty {
		g[row][col] = c
	}
}

// flameShape is the flame's half-width as a fraction of its base half-width
// at height y (0 at the logs, 1 at the tip): slightly pinched where it meets
// the wood, widest just above, then tapering to a point.
func flameShape(y float64) float64 {
	if y >= 1 {
		return 0
	}
	return math.Pow(1-y, 0.62) * (0.78 + 0.22*math.Min(1, y/0.2))
}

// flameMetrics converts a size into the flame's height and base half-width,
// both in cells.
func flameMetrics(s float64, rows int) (height, halfWidth float64) {
	return lerp(1.6, float64(rows)*0.97, s), lerp(2.6, 10.5, s)
}

const center = float64(Width-1) / 2

func drawFlame(g grid, rows int, f Frame, s float64) {
	if s < 0.01 {
		return
	}
	fh, bw := flameMetrics(s, rows)
	t := f.T

	// First pass: a heat field over the whole flame area.
	heat := make([][]float64, rows)
	for r := range heat {
		heat[r] = make([]float64, Width)
		y := (float64(r) + 0.5) / fh
		if y > 1.5 {
			continue
		}
		fr := float64(r)
		// The flame leans and dances more toward its tip.
		sway := (math.Sin(t*1.3+fr*0.45+float64(f.Seed%7))*0.8 +
			math.Sin(t*2.7+fr*0.8)*0.35) * y * (0.6 + 1.2*s)
		hw := math.Max(bw*flameShape(y), 0.6)
		for c := 0; c < Width; c++ {
			dx := (float64(c) - center - sway) / hw
			adx := math.Abs(dx)
			if adx > 2.4 {
				continue
			}
			h := (1 - adx) * (1 - 0.42*y)
			// Turbulence scrolls upward, so hot and cool pockets rise
			// through the flame like tongues of fire.
			n := fbm(float64(c)*0.42, fr*0.75-t*2.4, t*0.4, f.Seed)
			h += (n - 0.5) * (0.55 + 0.7*y)
			if y > 1 {
				h -= (y - 1) * 1.3
			}
			// Small fires burn a little cooler overall.
			heat[r][c] = h * (0.82 + 0.18*s)
		}
	}

	// Second pass: glyphs. Parentheses open toward the hotter side, so
	// each tongue of flame is outlined like ( ). A rising gap pattern keeps
	// the fire airy instead of a solid block.
	at := func(r, c int) float64 {
		if c < 0 || c >= Width {
			return 0
		}
		return heat[r][c]
	}
	for r := 0; r < rows; r++ {
		for c := 0; c < Width; c++ {
			lvl := min(int(heat[r][c]*9), MaxHeat)
			if lvl <= 0 {
				continue
			}
			gap := noise(float64(c)*1.1, float64(r)*0.9-t*3.1, t*0.7, f.Seed+33)
			if gap > 0.5+0.06*float64(lvl) {
				continue
			}
			gx := at(r, c+1) - at(r, c-1)
			g[rows-1-r][c] = Cell{Ch: flameGlyph(lvl, gx, gap), Kind: Flame, Heat: uint8(lvl)}
		}
	}
}

func flameGlyph(lvl int, gx, n float64) rune {
	switch {
	case lvl <= 1:
		return pick(".,'`", n)
	case lvl == 2 && n > 0.45:
		return pick("'`", n)
	case gx > 0.04:
		return '('
	case gx < -0.04:
		return ')'
	case n < 0.5:
		return '('
	default:
		return ')'
	}
}

func pick(chars string, n float64) rune {
	rs := []rune(chars)
	i := int(clamp(n, 0, 0.9999) * float64(len(rs)))
	return rs[i]
}

// logs is the log pile: two logs crossed over a bed of coals.
var logs = [BaseRows]string{
	",--==\\\\    //==--.",
	"'--==//    \\\\==--'",
}

func drawBase(g grid, rows int, f Frame) {
	glow := clamp(f.Glow, 0, 1)
	for i, line := range logs {
		rs := []rune(line)
		off := (Width - len(rs)) / 2
		for j, ch := range rs {
			c := off + j
			row := rows + i
			if ch == ' ' {
				// Embers glow in the gaps between the logs.
				if glow > 0 && inEmberBed(j, len(rs), i) {
					n := noise(float64(c)*0.9, float64(i)*1.3, f.T*1.7, f.Seed+11)
					lvl := int((n*0.9 + 0.25) * glow * 5)
					if lvl >= 1 {
						g[row][c] = Cell{Ch: pick(".,", n), Kind: Ember, Heat: uint8(min(lvl, 5))}
					}
				}
				continue
			}
			kind := Log
			if ch == '_' || ch == '.' || ch == '\'' || ch == '`' || ch == ',' {
				kind = LogShade
			}
			g[row][c] = Cell{Ch: ch, Kind: kind}
		}
	}
}

// inEmberBed reports whether position j of a base row of width w sits in the
// middle of the pile, where coals would collect.
func inEmberBed(j, w, row int) bool {
	mid := float64(w-1) / 2
	reach := 2.5 + float64(row)*1.5
	return math.Abs(float64(j)-mid) <= reach
}

// drawSparks sends embers up from the flame's tip. Each spark slot repeats
// on its own period and decides from a hash whether to appear this cycle,
// so sparks need no state between frames.
func drawSparks(g grid, rows int, f Frame, s float64) {
	if s < 0.05 {
		return
	}
	fh, bw := flameMetrics(s, rows)
	rate := 0.15 + 0.5*s
	for i := 0; i < 10; i++ {
		period := 1.6 + hash(i, 0, 0, f.Seed)*1.8
		pos := f.T/period + hash(i, 1, 0, f.Seed)
		cycle := int(math.Floor(pos))
		ph := pos - math.Floor(pos)
		if hash(i, cycle, 2, f.Seed) > rate {
			continue
		}
		x0 := center + (hash(i, cycle, 3, f.Seed)-0.5)*bw*1.2
		y0 := fh * (0.55 + 0.35*hash(i, cycle, 4, f.Seed))
		y := y0 + ph*(1.8+3.5*s)*(0.7+0.6*hash(i, cycle, 5, f.Seed))
		x := x0 + math.Sin(ph*4+hash(i, cycle, 6, f.Seed)*6)*0.9
		putSpark(g, rows, x, y, ph)
	}
}

// drawBursts throws a shower of sparks up from the fire for a moment after
// each burst time.
func drawBursts(g grid, rows int, f Frame, s float64) {
	const life = 1.8
	fh, _ := flameMetrics(math.Max(s, 0.25), rows)
	for _, b := range f.Bursts {
		dt := f.T - b
		if dt < 0 || dt > life {
			continue
		}
		seed := uint32(int64(b*1000)) ^ f.Seed
		for i := 0; i < 12; i++ {
			vx := (hash(i, 0, 7, seed) - 0.5) * 7
			vy := 4 + hash(i, 0, 8, seed)*5
			delay := hash(i, 0, 9, seed) * 0.3
			tt := dt - delay
			if tt < 0 {
				continue
			}
			x := center + vx*tt
			y := fh*0.5 + vy*tt - 2.2*tt*tt
			putSpark(g, rows, x, y, tt/(life-delay))
		}
	}
}

func putSpark(g grid, rows int, x, y, ph float64) {
	if ph < 0 || ph >= 1 {
		return
	}
	row := rows - 1 - int(math.Floor(y))
	col := int(math.Round(x))
	if row < 0 || row >= rows {
		return
	}
	var ch rune
	var heat uint8
	switch {
	case ph < 0.25:
		ch, heat = '*', 7
	case ph < 0.55:
		ch, heat = '\'', 6
	case ph < 0.8:
		ch, heat = '.', 4
	default:
		ch, heat = '.', 2
	}
	g.setIfEmpty(row, col, Cell{Ch: ch, Kind: Spark, Heat: heat})
}

// drawSmoke lets a few wisps curl up after the fire goes out.
func drawSmoke(g grid, rows int, f Frame) {
	amt := clamp(f.Smoke, 0, 1)
	if amt <= 0 {
		return
	}
	for i := 0; i < 5; i++ {
		period := 3.5 + hash(i, 0, 20, f.Seed)*2
		pos := f.T/period + hash(i, 1, 20, f.Seed)
		cycle := int(math.Floor(pos))
		ph := pos - math.Floor(pos)
		if hash(i, cycle, 21, f.Seed) > amt {
			continue
		}
		y := ph * float64(rows) * 0.9
		x := center + (hash(i, cycle, 22, f.Seed)-0.5)*3 + math.Sin(ph*5+float64(i))*1.4*ph
		row := rows - 1 - int(y)
		col := int(math.Round(x))
		ch := '('
		if math.Cos(ph*5+float64(i)) > 0 {
			ch = ')'
		}
		if ph > 0.6 {
			ch = '~'
		}
		g.setIfEmpty(row, col, Cell{Ch: ch, Kind: Smoke})
	}
}

// hash maps integer coordinates to a stable pseudo-random value in [0, 1].
func hash(x, y, z int, seed uint32) float64 {
	h := uint32(x)*0x27d4eb2d ^ uint32(y)*0x165667b1 ^ uint32(z)*0x9e3779b1 ^ seed*0x85ebca6b
	h ^= h >> 15
	h *= 0x2c1b3c6d
	h ^= h >> 12
	h *= 0x297a2d39
	h ^= h >> 15
	return float64(h) / float64(math.MaxUint32)
}

// noise is smooth 3D value noise in [0, 1].
func noise(x, y, z float64, seed uint32) float64 {
	fx, fy, fz := math.Floor(x), math.Floor(y), math.Floor(z)
	ix, iy, iz := int(fx), int(fy), int(fz)
	u, v, w := smoothstep(x-fx), smoothstep(y-fy), smoothstep(z-fz)
	corner := func(dx, dy, dz int) float64 { return hash(ix+dx, iy+dy, iz+dz, seed) }
	x00 := lerp(corner(0, 0, 0), corner(1, 0, 0), u)
	x10 := lerp(corner(0, 1, 0), corner(1, 1, 0), u)
	x01 := lerp(corner(0, 0, 1), corner(1, 0, 1), u)
	x11 := lerp(corner(0, 1, 1), corner(1, 1, 1), u)
	return lerp(lerp(x00, x10, v), lerp(x01, x11, v), w)
}

func fbm(x, y, z float64, seed uint32) float64 {
	return 0.65*noise(x, y, z, seed) + 0.35*noise(x*2.1, y*2.1, z*1.7, seed+101)
}

func smoothstep(t float64) float64 { return t * t * (3 - 2*t) }

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }
