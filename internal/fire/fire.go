// Package fire draws an animated ASCII campfire: a loose, messy fire
// licking up through a pile of sticks in a ring of rocks, embers drifting
// off to the sides, and the rocks nearest the flames warming in their light.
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
	Ember
	Smoke
	Stone
	StoneEdge  // the lit top edge of a rock
	StoneShade // the underside of a rock
	Wood
	WoodShade
	WoodEnd // a log's cut face, seen end-on
	Ground  // pebbles, ash and twigs
)

// Cell is one character of the picture.
type Cell struct {
	Ch   rune
	Kind Kind
	// Heat runs from 1 (coolest) to MaxHeat (hottest) for Flame, Spark and
	// Ember cells.
	Heat uint8
	// Light is how much firelight falls on a rock, stick or bit of ground,
	// from 0 (none) to MaxLight.
	Light uint8
}

// Solid reports whether the cell is a rock, stick or bit of ground, the
// things firelight falls on.
func (c Cell) Solid() bool { return c.Kind >= Stone }

const (
	// Width is the picture's width in columns. It never changes, so the
	// layout around the fire stays put while the fire grows.
	Width = 40
	// MaxRows is the tallest the picture gets: the ring of rocks plus room
	// above it for the flames to rise into.
	MaxRows = 17
	// MinRows is the shortest picture that still shows the whole fire pit.
	MinRows = 9
	// MaxHeat is the hottest heat level.
	MaxHeat = 8
	// MaxLight is the brightest firelight level.
	MaxLight = 3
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
	// Glow is how brightly the coals shine, from 0 to 1.
	Glow float64
}

// sprite is a piece of scenery whose bottom row sits at row, starting at
// column col. Spaces in its art are see-through.
type sprite struct {
	row, col int
	art      []string
}

// ring is a fire pit seen from a little above: a circle of rocks with the
// log pile in the middle and ash and pebbles about. Rocks at the back sit
// higher and smaller than rocks in front, so the circle reads in
// perspective. Rows count from the top of the ring.
type ring struct {
	rows   int // height
	floor  int // the row the logs lie on and the flames rise from
	rocks  []sprite
	ground []string
}

var (
	bigRing = ring{
		rows: 11, floor: 5,
		rocks: []sprite{
			{0, 11, []string{"(__)"}}, {0, 18, []string{"(_)"}}, {0, 25, []string{".-."}},
			{1, 6, []string{".-."}}, {1, 30, []string{"(__)"}},
			{2, 3, []string{"(_)"}}, {2, 34, []string{"(_)"}},
			{4, 1, []string{" ,-.", "(__)"}}, {4, 35, []string{".-.", "(__)"}},
			{6, 0, []string{" .-. ", "(___)"}}, {6, 35, []string{" .-.", "(___)"}},
			{8, 2, []string{" .--. ", "(____)"}}, {8, 32, []string{" ,--. ", "(____)"}},
			{9, 8, []string{" .-^-. ", "(_____)"}}, {9, 26, []string{" .---. ", "(_____)"}},
			{10, 14, []string{" .--. ", "(____)"}}, {10, 20, []string{" ,---. ", "(_____)"}},
		},
		ground: []string{
			"", "", "", ".", "", "",
			"        .   ,          `    .   '      ",
			"          `      . ,      .            ",
			"                   '   .               ",
			"",
			"  ,                                  . ",
		},
	}
	smallRing = ring{
		rows: 7, floor: 2,
		rocks: []sprite{
			{0, 12, []string{"(__)"}}, {0, 19, []string{"(_)"}}, {0, 25, []string{".-."}},
			{1, 5, []string{".-."}}, {1, 31, []string{"(__)"}},
			{3, 1, []string{" ,-.", "(__)"}}, {3, 35, []string{".-.", "(__)"}},
			{5, 2, []string{" .--. ", "(____)"}}, {5, 32, []string{" ,--. ", "(____)"}},
			{6, 9, []string{" .-^-. ", "(_____)"}}, {6, 25, []string{" .---. ", "(_____)"}},
			{6, 16, []string{" .--. ", "(____)"}},
		},
		ground: []string{
			"", "", "",
			"         .   ,        `   .   '         ",
			"", "",
			" ,                                    .",
		},
	}

	// logs lie across the middle of the pit; % marks the bed of coals.
	logs = "~==(@)=-%%%%%%%%-=(@)==~"

	// stickTop rises from the pile through the flames: offsets from the
	// fire's center, in rows above the floor and columns.
	stickTop = []struct {
		up, col int
		ch      rune
	}{
		{1, 2, '|'}, {2, 2, '|'}, {3, 3, '/'},
	}
)

// Render draws the frame into a picture rows tall (at most MaxRows). Tall
// pictures get the big ring of rocks; every row is exactly Width cells.
func Render(f Frame, rows int) [][]Cell {
	rows = max(0, min(rows, MaxRows))
	rg := smallRing
	if rows >= bigRing.rows+3 {
		rg = bigRing
	}
	// Draw at least the whole ring, then crop to the rows asked for.
	full := max(rows, rg.rows)
	g := newGrid(full, Width)
	top := full - rg.rows
	floor := top + rg.floor
	s := clamp(f.Size, 0, 1)

	drawGround(g, top, rg.ground)
	drawRocks(g, top, rg, true)
	drawSmoke(g, floor, f)
	drawFlame(g, floor, f, s)
	drawLogs(g, floor, f)
	drawRocks(g, top, rg, false)
	drawEmbers(g, floor, f, s)
	drawSparks(g, floor, f, s)
	drawBursts(g, floor, f, s)
	light(g, floor, f, s)
	return g[full-rows:]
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

const center = float64(Width-1) / 2

func drawGround(g grid, top int, lines []string) {
	for i, line := range lines {
		for j, ch := range []rune(line) {
			if ch != ' ' && g.inside(top+i, j) {
				g[top+i][j] = Cell{Ch: ch, Kind: Ground}
			}
		}
	}
}

// drawRocks paints the rocks behind the fire (back) or in front of it.
func drawRocks(g grid, top int, rg ring, back bool) {
	for _, sp := range rg.rocks {
		if (sp.row < rg.floor) != back {
			continue
		}
		for i, line := range sp.art {
			row := top + sp.row - (len(sp.art) - 1 - i)
			for j, ch := range []rune(line) {
				if ch != ' ' && g.inside(row, sp.col+j) {
					g[row][sp.col+j] = Cell{Ch: ch, Kind: stoneKind(ch)}
				}
			}
		}
	}
}

// stoneKind shades a rock: its rim catches the light and its underside
// falls in shadow.
func stoneKind(ch rune) Kind {
	switch ch {
	case '.', '-', '^', ',':
		return StoneEdge
	case '_', '\'', '`':
		return StoneShade
	}
	return Stone
}

// drawLogs paints the log pile over the flames, so the fire looks like it
// burns through it, and lights the coals in its bed.
func drawLogs(g grid, floor int, f Frame) {
	glow := clamp(f.Glow, 0, 1)
	left := Width/2 - len(logs)/2
	for j, ch := range []rune(logs) {
		col := left + j
		switch {
		case ch == '%':
			n := noise(float64(col)*0.9, 0, f.T*1.7, f.Seed+11)
			lvl := min(int((n*0.9+0.3)*glow*6), 6)
			if lvl < 1 {
				// Cold coals are just ash.
				if a := hash(col, 0, 50, f.Seed); a > 0.4 {
					g[floor][col] = Cell{Ch: pick(".,'`", a), Kind: Ground}
				}
				continue
			}
			coal := '.'
			if lvl >= 5 {
				coal = '*'
			} else if lvl >= 3 {
				coal = ':'
			}
			g[floor][col] = Cell{Ch: coal, Kind: Ember, Heat: uint8(lvl)}
		case ch == '@':
			g[floor][col] = Cell{Ch: ch, Kind: WoodEnd}
		default:
			g[floor][col] = Cell{Ch: ch, Kind: Wood}
		}
	}
	for _, p := range stickTop {
		row, col := floor-p.up, (Width-1)/2+p.col
		if g.inside(row, col) {
			g[row][col] = Cell{Ch: p.ch, Kind: Wood}
		}
	}
}

// A fire is a few tongues of flame side by side. Offsets and widths are in
// units of the fire's half-width; heights are fractions of its full height.
var tongues = []struct {
	off, height, width, phase, from float64
}{
	{0, 1, 0.75, 0, 0},
	{-0.5, 0.62, 0.55, 1.9, 0.12},
	{0.52, 0.74, 0.55, 3.7, 0.2},
	{-0.95, 0.36, 0.4, 5.1, 0.45},
	{1, 0.42, 0.38, 2.3, 0.55},
}

// flameShape is a tongue's half-width as a fraction of its base half-width
// at height y (0 at the floor, 1 at the tip): slightly pinched where it
// meets the wood, widest just above, then tapering to a point.
func flameShape(y float64) float64 {
	if y >= 1 {
		return 0
	}
	return math.Pow(1-y, 0.62) * (0.78 + 0.22*math.Min(1, y/0.2))
}

// flameMetrics converts a size into the fire's height and half-width in
// cells, given how many rows there are from the floor up.
func flameMetrics(s float64, room int) (height, halfWidth float64) {
	return lerp(2.4, float64(room)*0.92, s), lerp(3.4, 11.5, s)
}

func drawFlame(g grid, floor int, f Frame, s float64) {
	if s < 0.01 {
		return
	}
	room := floor + 1
	fh, bw := flameMetrics(s, room)
	t := f.T

	// The fire breathes: its height swells and settles slowly, and it
	// flares up for a moment whenever sparks burst out of it.
	flare := flareAt(f)
	fh *= (0.93 + 0.14*noise(t*0.3, 0.5, 0, f.Seed+5)) * (1 + 0.35*flare)
	bw *= 1 + 0.1*flare
	gust := gustAt(t, f.Seed)

	// First pass: a heat field, the hottest tongue at each cell plus
	// turbulence that scrolls upward like rising pockets of flame.
	heat := make([][]float64, room)
	for r := range heat {
		heat[r] = make([]float64, Width)
		fr := float64(r)
		for c := 0; c < Width; c++ {
			best := -1.0
			for _, tg := range tongues {
				grow := smoothstep(clamp((s-tg.from)/0.3, 0, 1))
				if grow <= 0 {
					continue
				}
				th := fh * tg.height * grow * (0.86 + 0.14*math.Sin(t*0.7+tg.phase))
				y := (fr + 0.5) / th
				if y > 1.5 {
					continue
				}
				sway := (math.Sin(t*1.3+fr*0.45+tg.phase+float64(f.Seed%7))*0.8 +
					math.Sin(t*2.7+fr*0.8+tg.phase*0.5)*0.35) * y * (0.6 + 1.2*s)
				// A gust leans the whole fire, most of all at the tips.
				sway += gust * math.Pow(y, 1.5) * (1 + 2*s)
				hw := math.Max(bw*tg.width*flameShape(y), 0.6)
				dx := (float64(c) - center - tg.off*bw - sway) / hw
				h := (1 - math.Abs(dx)) * (1 - 0.42*y)
				if y > 1 {
					h -= (y - 1) * 1.3
				}
				best = math.Max(best, h)
			}
			if best <= -0.9 {
				continue
			}
			n := fbm(float64(c)*0.42, fr*0.75-t*2.4, t*0.4, f.Seed)
			best += (n - 0.5) * (0.55 + 0.7*fr/fh)
			// Small fires burn a little cooler overall.
			heat[r][c] = best * (0.88 + 0.12*s) * (1 + 0.12*flare)
		}
	}

	// Second pass: glyphs. Parentheses open toward the hotter side, so each
	// tongue is outlined like ( ). A rising gap pattern keeps the fire airy
	// and ragged instead of a solid block.
	at := func(r, c int) float64 {
		if c < 0 || c >= Width {
			return 0
		}
		return heat[r][c]
	}
	for r := 0; r < room; r++ {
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
			g[floor-r][c] = Cell{Ch: flameGlyph(lvl, gx, gap), Kind: Flame, Heat: uint8(lvl)}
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

// flareAt is how hard the fire is flaring from recent bursts of sparks,
// from 0 to about 1: a quick swell, then a slow settle.
func flareAt(f Frame) float64 {
	flare := 0.0
	for _, b := range f.Bursts {
		if dt := f.T - b; dt >= 0 && dt < 3 {
			flare = math.Max(flare, math.Min(1, dt/0.15)*math.Exp(-dt/0.7))
		}
	}
	return flare
}

// gustAt is the wind leaning the fire now and then, in columns at the tip:
// mostly calm, with a gust every so often that pushes one way and dies off.
func gustAt(t float64, seed uint32) float64 {
	w := noise(t*0.17, 3.3, 0, seed+9)*2 - 1
	strength := smoothstep(clamp((math.Abs(w)-0.3)/0.4, 0, 1))
	if w < 0 {
		strength = -strength
	}
	return strength * 1.6
}

func pick(chars string, n float64) rune {
	rs := []rune(chars)
	i := int(clamp(n, 0, 0.9999) * float64(len(rs)))
	return rs[i]
}

// drawEmbers scatters glowing bits that drift up and away on either side,
// well past the flames, so the fire looks loose and alive. Each ember slot
// repeats on its own period and decides from a hash whether to show this
// cycle, so embers need no state between frames.
func drawEmbers(g grid, floor int, f Frame, s float64) {
	if s < 0.05 {
		return
	}
	fh, bw := flameMetrics(s, floor+1)
	spread := bw + 4 + 6*s
	rate := 0.2 + 0.6*s
	for i := 0; i < 18; i++ {
		period := 3 + hash(i, 0, 40, f.Seed)*4
		pos := f.T/period + hash(i, 1, 40, f.Seed)
		cycle := int(math.Floor(pos))
		ph := pos - math.Floor(pos)
		if hash(i, cycle, 41, f.Seed) > rate {
			continue
		}
		side := hash(i, cycle, 42, f.Seed)*2 - 1
		x := center + side*spread + math.Sin(ph*4.7+float64(i))*1.5
		y := hash(i, cycle, 43, f.Seed)*fh*0.75 + ph*(1.5+2.5*s)
		row, col := floor-int(math.Floor(y)), int(math.Round(x))
		// Embers cool as they rise, and twinkle as they go.
		tw := noise(float64(i)*1.7, f.T*3.5, 0, f.Seed+61)
		if tw < 0.22 {
			continue
		}
		heat := uint8(clamp(1+(1-ph)*4.9*(0.55+0.6*tw), 1, MaxHeat))
		ch := '.'
		if hv := hash(i, cycle, 44, f.Seed); hv > 0.8 {
			ch = '\''
		} else if hv > 0.68 {
			ch = ','
		}
		if row < floor {
			g.setIfEmpty(row, col, Cell{Ch: ch, Kind: Spark, Heat: heat})
		}
	}
}

// drawSparks sends sparks up from the flame's tip.
func drawSparks(g grid, floor int, f Frame, s float64) {
	if s < 0.05 {
		return
	}
	fh, bw := flameMetrics(s, floor+1)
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
		drift := math.Sin(ph*4 + hash(i, cycle, 6, f.Seed)*6)
		putSpark(g, floor, center+(x0-center)+drift*0.9, y, ph, drift*0.9)
	}
}

// drawBursts throws a shower of sparks up and out from the fire for a
// moment after each burst time.
func drawBursts(g grid, floor int, f Frame, s float64) {
	const life = 1.8
	fh, _ := flameMetrics(math.Max(s, 0.25), floor+1)
	for _, b := range f.Bursts {
		dt := f.T - b
		if dt < 0 || dt > life {
			continue
		}
		seed := uint32(int64(b*1000)) ^ f.Seed
		for i := 0; i < 14; i++ {
			vx := (hash(i, 0, 7, seed) - 0.5) * 12
			vy := 4 + hash(i, 0, 8, seed)*5
			delay := hash(i, 0, 9, seed) * 0.3
			tt := dt - delay
			if tt < 0 {
				continue
			}
			x := center + vx*tt
			y := fh*0.45 + vy*tt - 2.2*tt*tt
			putSpark(g, floor, x, y, tt/(life-delay), vx/(vy-4.4*tt+0.01))
		}
	}
}

// putSpark draws a spark at height y above the floor. Fresh sparks streak
// in the direction they fly (slope is sideways motion per row climbed),
// then cool to dots.
func putSpark(g grid, floor int, x, y, ph, slope float64) {
	if ph < 0 || ph >= 1 || y < 0 {
		return
	}
	row := floor - int(math.Floor(y))
	col := int(math.Round(x))
	if row < 0 || row >= floor {
		return
	}
	var ch rune
	var heat uint8
	switch {
	case ph < 0.3 && slope > 0.6:
		ch, heat = '/', 7
	case ph < 0.3 && slope < -0.6:
		ch, heat = '\\', 7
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
func drawSmoke(g grid, floor int, f Frame) {
	amt := clamp(f.Smoke, 0, 1)
	if amt <= 0 {
		return
	}
	for i := 0; i < 5+int(amt*5); i++ {
		period := 3.5 + hash(i, 0, 20, f.Seed)*2
		pos := f.T/period + hash(i, 1, 20, f.Seed)
		cycle := int(math.Floor(pos))
		ph := pos - math.Floor(pos)
		if hash(i, cycle, 21, f.Seed) > amt {
			continue
		}
		y := ph * float64(floor) * 0.95
		x := center + (hash(i, cycle, 22, f.Seed)-0.5)*5 + math.Sin(ph*5+float64(i))*1.6*ph
		row := floor - 1 - int(y)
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

// light works out how much firelight falls on each rock, stick and bit of
// ground: brightest close to the coals, flickering with the flames, and
// fading as the fire dies down.
func light(g grid, floor int, f Frame, s float64) {
	glow := clamp(f.Glow, 0, 1)
	if glow <= 0 {
		return
	}
	strength := glow * (0.45 + 0.55*s) * (1 + 0.3*flareAt(f))
	reach := 4 + 7*s // in rows; columns count half, since cells are tall
	for r, row := range g {
		for c := range row {
			cell := &row[c]
			if !cell.Solid() {
				continue
			}
			d := math.Hypot((float64(c)-center)*0.5, float64(r-floor))
			l := strength * math.Max(0, 1-d/reach)
			l *= 0.8 + 0.35*noise(float64(c)*0.3, float64(r)*0.5, f.T*2.2, f.Seed+7)
			cell.Light = uint8(clamp(math.Floor(l*float64(MaxLight+1)), 0, MaxLight))
		}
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
