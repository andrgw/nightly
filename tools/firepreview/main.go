// Command firepreview writes an HTML page that animates the campfire at
// several sizes on dark and light backgrounds. It is a design aid for tuning
// the fire's shape and palette:
//
//	go run ./tools/firepreview > /tmp/fire.html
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

type panel struct {
	Label  string     `json:"label"`
	Frames [][]string `json:"frames"` // each frame: rows of chars, then rows of codes
}

func code(c fire.Cell) byte {
	switch c.Kind {
	case fire.Flame:
		return 'a' + c.Heat - 1
	case fire.Spark:
		return 'A' + c.Heat - 1
	case fire.Ember:
		return '1' + c.Heat - 1
	case fire.Log:
		return 'l'
	case fire.LogShade:
		return 's'
	case fire.Smoke:
		return 'm'
	}
	return '0'
}

func frames(f fire.Frame, rows, n int) [][]string {
	var out [][]string
	start := f.T
	for i := 0; i < n; i++ {
		f.T = start + float64(i)*0.1
		g := fire.Render(f, rows)
		var chars, codes []string
		for _, row := range g {
			var a, b strings.Builder
			for _, c := range row {
				a.WriteRune(c.Ch)
				b.WriteByte(code(c))
			}
			chars = append(chars, a.String())
			codes = append(codes, b.String())
		}
		out = append(out, append(chars, codes...))
	}
	return out
}

func main() {
	n := flag.Int("frames", 30, "frames per panel")
	what := flag.String("what", "sizes", "sizes or out")
	flag.Parse()

	var panels []panel
	switch *what {
	case "sizes":
		for _, s := range []float64{0.22, 0.38, 0.54, 0.7, 0.85, 1} {
			f := fire.Frame{Size: s, T: 10, Seed: 7, Glow: 1, Bursts: []float64{11}}
			panels = append(panels, panel{Label: fmt.Sprintf("size %.2f", s), Frames: frames(f, fire.MaxFlameRows, *n)})
		}
	case "out":
		panels = append(panels, panel{Label: "just put out", Frames: frames(fire.Frame{Size: 0, T: 10, Seed: 3, Glow: 0.4, Smoke: 0.8}, fire.MaxFlameRows, *n)})
		panels = append(panels, panel{Label: "cold", Frames: frames(fire.Frame{Size: 0, T: 10, Seed: 3}, fire.MaxFlameRows, 2)})
	}

	colors := func(t theme.Theme) map[string]string {
		m := map[string]string{"l": string(t.Log), "s": string(t.LogShade), "m": string(t.Smoke)}
		for h := 1; h <= fire.MaxHeat; h++ {
			m[string(rune('a'+h-1))] = string(t.Flame[h])
			m[string(rune('A'+h-1))] = string(t.Flame[h])
			m[string(rune('1'+h-1))] = string(t.Flame[h])
		}
		return m
	}
	data, _ := json.Marshal(map[string]any{
		"panels": panels,
		"dark":   colors(theme.Dark),
		"light":  colors(theme.Light),
	})
	fmt.Fprintf(os.Stdout, page, data)
}

const page = `<!doctype html><meta charset=utf-8><title>fire preview</title>
<style>
body{margin:0;padding:16px;font:13px/1.15 Menlo,monospace;background:#888;display:flex;flex-wrap:wrap;gap:10px}
.p{display:flex;flex-direction:column;gap:4px}
.p b{font-weight:normal;color:#eee}
.row{display:flex;gap:4px}
pre{margin:0;padding:10px 12px;border-radius:6px;font:inherit}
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
function draw(pre,frame,cols){
  const n=frame.length/2;let h='';
  for(let r=0;r<n;r++){
    const ch=frame[r],cd=frame[n+r];
    for(let i=0;i<ch.length;i++){
      const c=cd[i];
      if(c==='0'){h+=ch[i]===' '?' ':ch[i];continue}
      h+='<span style="color:'+cols[c]+'">'+ch[i].replace('&','&amp;').replace('<','&lt;')+'</span>';
    }
    h+='\n';
  }
  pre.innerHTML=h;
}
let k=0;
function tick(){for(const [p,[d,l]] of els){const f=p.frames[k%%p.frames.length];draw(d,f,D.dark);draw(l,f,D.light)}k++}
tick();setInterval(tick,100);
</script>`
