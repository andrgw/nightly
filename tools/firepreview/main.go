// Command firepreview writes an HTML page that animates the campfire at
// several sizes on dark and light backgrounds. It is a design aid for tuning
// the fire's shape and palette:
//
//	go run ./tools/firepreview > fire.html
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/andrgw/nightly/internal/fire"
	"github.com/andrgw/nightly/internal/theme"
)

// palette assigns each color a one-character code, so frames stay small.
type palette struct {
	codes  map[string]byte
	Colors []string `json:"colors"`
}

func (p *palette) code(c string) byte {
	if c == "" {
		return ' '
	}
	if k, ok := p.codes[c]; ok {
		return k
	}
	// Codes run from 'A' upward, skipping the backslash.
	k := byte('A' + len(p.Colors))
	if k >= '\\' {
		k++
	}
	p.codes[c] = k
	p.Colors = append(p.Colors, c)
	return k
}

type panel struct {
	Label string `json:"label"`
	// Each frame is rows of characters, then rows of dark codes, then rows
	// of light codes.
	Frames [][]string `json:"frames"`
}

func frames(f fire.Frame, rows, n int, dark, light *palette) [][]string {
	var out [][]string
	start := f.T
	for i := 0; i < n; i++ {
		f.T = start + float64(i)*0.1
		g := fire.Render(f, rows)
		var chars, dcodes, lcodes []string
		for _, row := range g {
			var a, d, l strings.Builder
			for _, c := range row {
				a.WriteRune(c.Ch)
				d.WriteByte(dark.code(string(theme.Dark.CellColor(c))))
				l.WriteByte(light.code(string(theme.Light.CellColor(c))))
			}
			chars, dcodes, lcodes = append(chars, a.String()), append(dcodes, d.String()), append(lcodes, l.String())
		}
		out = append(out, append(append(chars, dcodes...), lcodes...))
	}
	return out
}

func main() {
	n := flag.Int("frames", 30, "frames per panel")
	what := flag.String("what", "sizes", "sizes, long or out")
	flag.Parse()

	dark := &palette{codes: map[string]byte{}}
	light := &palette{codes: map[string]byte{}}
	var panels []panel
	add := func(label string, f fire.Frame, rows, count int) {
		panels = append(panels, panel{Label: label, Frames: frames(f, rows, count, dark, light)})
	}
	switch *what {
	case "sizes":
		for _, s := range []float64{0.22, 0.38, 0.54, 0.7, 0.85, 1} {
			add(fmt.Sprintf("size %.2f", s), fire.Frame{Size: s, T: 10, Seed: 7, Glow: 1, Bursts: []float64{11}}, fire.MaxRows, *n)
		}
	case "long":
		add("size 0.85, long run", fire.Frame{Size: 0.85, T: 0, Seed: 7, Glow: 1, Bursts: []float64{4, 15}}, fire.MaxRows, *n)
	case "out":
		add("just put out", fire.Frame{Size: 0, T: 10, Seed: 3, Glow: 0.5, Smoke: 0.8}, fire.MaxRows, *n)
		add("cold", fire.Frame{Size: 0, T: 10, Seed: 3}, fire.MaxRows, 2)
	}
	data, _ := json.Marshal(map[string]any{"panels": panels, "dark": dark.Colors, "light": light.Colors})
	fmt.Fprintf(os.Stdout, page, data)
}

const page = `<!doctype html><meta charset=utf-8><title>fire preview</title>
<style>
body{margin:0;padding:12px;font:7.5px/1.2 Menlo,monospace;background:#888;display:flex;flex-wrap:wrap;gap:10px}
.p{display:flex;flex-direction:column;gap:4px}
.p b{font-weight:normal;color:#eee}
.row{display:flex;gap:4px}
pre{margin:0;padding:8px 10px;border-radius:6px;font:inherit}
.dark{background:#141110;color:#ddd}.light{background:#fbfaf8;color:#222}
</style><body><script>
const D=%s;
const els=[];
for(const p of D.panels){
  const w=document.createElement('div');w.className='p';
  w.innerHTML='<b>'+p.label+'</b><div class=row><pre class=dark></pre><pre class=light></pre></div>';
  document.body.appendChild(w);
  els.push([p,w.querySelectorAll('pre')]);
}
const code=c=>{let k=c.charCodeAt(0)-65;if(c.charCodeAt(0)>92)k--;return k};
function draw(pre,frame,off,cols){
  const n=frame.length/3;let h='';
  for(let r=0;r<n;r++){
    const ch=frame[r],cd=frame[off*n+r];
    for(let i=0;i<ch.length;i++){
      const c=cd[i];
      const t=ch[i]==='<'?'&lt;':ch[i]==='&'?'&amp;':ch[i];
      if(c===' '){h+=t;continue}
      h+='<span style="color:'+cols[code(c)]+'">'+t+'</span>';
    }
    h+='\n';
  }
  pre.innerHTML=h;
}
let k=0;
function tick(){for(const [p,[d,l]] of els){const f=p.frames[k%%p.frames.length];draw(d,f,1,D.dark);draw(l,f,2,D.light)}k++}
tick();setInterval(tick,100);
</script>`
