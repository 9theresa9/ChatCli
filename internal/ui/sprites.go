package ui

import (
	"fmt"
	"strings"
)

// Two square pixels share one terminal cell. Dots use the black canvas.
type sprite struct {
	name, face string
	tint       int
	pixels     []string
}

var sprites = []sprite{
	{"Cat", "=^.^=", 3, []string{
		"...x.........x",
		"...xx.......xx..xxx",
		"..xppx.....xppx...xx",
		"..xppxxxxxxxppx....x",
		".xxxxxxxxxxxxxxx...x",
		".xxxxxxxxxxxxxxx...x",
		"xxxx#xxxxxxx#xxxx.xx",
		"xxxx#xxxxxxx#xxxx.x",
		"xxwwxx#x#x#xxwwxx",
		"xxwwxxx#x#xxxwwxx",
		"xxxxxxxxxxxxxxxxx",
		".xxx..xxxx..xxxx",
		"..x.xx.xx.xx.xx",
		"....xx....xx",
	}},
	{"Robot", "[o.o]", 6, []string{
		"........yyy",
		"........yyy",
		".........x",
		"....xxxxxxxxxxx",
		"...xx.........xx",
		".x.x..ww...ww..x.x",
		".x.x..ww...ww..x.x",
		".x.xx.........xx.x",
		"....xxxxxxxxxxx",
		".......xxxxx",
		"....xx.xwwwx.xx",
		"....xx.w#w#w.xx",
		".......xxxxx",
		"......xx...xx",
	}},
	{"Penguin", "(oVo)", 10, []string{
		"......xxxxxx....w",
		"....xxxxxxxxxx..w.w",
		"...xxxwwwxwwwxx..w",
		"...xxwwwwwwwwwx",
		"...xww#wwww#wwx.xx",
		"...xww#wwww#wwxxxx",
		"..xxwwwwyywwwwxxx",
		".xxxxwwwyywwwxxx",
		"xxx.xwwwwwwwwxx",
		"xx.xwwwwwwwwwwx",
		"...xwwwwwwwwwwx",
		"...xxwwwwwwwwxx",
		"....xx.wwww.xx",
		".....yy....yy",
	}},
	{"Rabbit", "(\".\")", 8, []string{
		"....xx.....xx",
		"...xppx...xppx",
		"...xppx...xppx",
		"...xppx...xppx",
		"...xppx...xppx",
		"....xxxxxxxxx",
		"..xxxxxxxxxxxxx",
		".xxxxxxxxxxxxxxx",
		".xxx#xxxxxxx#xxx",
		".xxx#xxwwwxx#xxx",
		".xppxxxw#wxxxppx",
		"..xxxxxwwwxxxxx",
		"....xxxxxxxxx",
		"....www...www",
	}},
	{"Fox", "<^.^>", 2, []string{
		".x...........x",
		".xxx.......xxx",
		".xwwxxxxxxxwwx",
		".xxwxxxxxxxwxx...ww",
		".xxxxxxxxxxxxx..www",
		"xxxx#xxxxx#xxxx.www",
		"wwxx#xxxxx#xxww.xxx",
		".wwwxxwwwxxwww..xxx",
		"..wwwww#wwwww..xxxx",
		"....xwwwwwx...xxxx",
		"....xxwwwxx..xxxx",
		"....xxwwwxxxxxxx",
		"....xxx.xxx.xx",
		"....##...##",
	}},
	{"Frog", "(O-O)", 9, []string{
		"",
		"...xxxx...xxxx",
		"..xwwwwx.xwwwwx",
		"..xw##wxxxw##wx",
		"..xw##wxxxw##wx",
		".xxxxxxxxxxxxxxx",
		"xxppxxxxxxxxxppxx",
		"xxxx#xxxxxxx#xxxx",
		".xxxx#######xxxx",
		"...xxxxxxxxxxx",
		".xxxxwwwwwwwxxxx",
		"xxxxxwwwwwwwxxxxx",
		".xxx.xwwwwwx.xxx",
		"xxx.xxx...xxx.xxx",
	}},
	{"Yuki", "^o.o^", 1, []string{
		"...ww........ww",
		"...wpwwwwwwwwpw",
		"...wwlhhhhhhlww",
		"..whhwhhhhwhhxxw",
		"..whhlhhhlhhxwxw",
		".whhlsshhshsslhhw",
		".whhdddshhsdddhhw",
		".whhsTxsshsxTshhw",
		".whhspssssspshhw",
		".whhlsssdssslhhw",
		"whhhwNsssssNwhhhw",
		"whhwNwwNNNwwNwhhw",
		".whNNNxxyxxNNNhw",
		"..NNNNxNNNxNNNN",
	}},
	{"Kuro", "^o.-^", 5, []string{
		"...DD........DD",
		"...DVD......DVD",
		"...DVDDDDDDDDVD",
		"..DDDDVDDDDDDDDD",
		"..DDDVDDDDDDyDDDD",
		".DDDDsDDDDDDyyyDD",
		"DDDddddDDDsDsDDDD",
		".DDdsYysDDsdddDDD",
		"DDDssyyssDssssDDDD",
		".DDDspssddsspDDD",
		"..DDdsssppssdDD",
		"...DDxxxxxxxDD",
		"..DVVDxDDDxDVVD",
		".DVVVVyDDDyVVVVD",
	}},
	{"Momo", "^o.o^", 2, []string{
		"...RR........RR",
		"...RcrrrrrrrrcR",
		"..RcrrRrrrrRrrcR",
		".rrxxrrrccrrrxxrr",
		"rrrxxrrrRrrrrxxrrr",
		".rxrrxrrRrrrxrrxr",
		"..rrdddrrrsdddrr",
		".rrrsBxsrrsxBsrrr",
		"..rrsxxssssxxsrr",
		"..rrsppssssppsrr",
		"...rrsssdssssrr",
		"...crrcsssscrrc",
		"..cccCccCCCccccc",
		"..ccCCCccCcccCcc",
	}},
	{"Classic", "[o^o]", 1, nil},
}

type appearance struct{ Shape, Color int }

func (a appearance) tint() int {
	if a.Color != 0 {
		return a.Color
	}
	return sprites[a.Shape].tint
}
func (a appearance) ink() int {
	if a.Color == 0 {
		switch sprites[a.Shape].name {
		case "Yuki":
			return 51
		case "Momo":
			return 161
		case "Kuro":
			return 135
		}
	}
	if a.tint() == 3 {
		return 122
	}
	return inks[a.tint()-1]
}
func (a appearance) face(plain bool) string {
	if a.Shape == len(sprites)-1 {
		return mini(plain, a.tint())
	}
	return paint(plain, a.ink(), sprites[a.Shape].face)
}

// Use the original half-block art only when every row fits. The compact
// portraits are separate drawings, never sampled from the large ones.
func (a appearance) portrait(plain bool, columns, rows int) []string {
	if full := portraits[sprites[a.Shape].name]; !plain && full != nil && columns >= 30 && rows >= len(full)/2 {
		return a.blocks(full, 30)
	}
	s := sprites[a.Shape]
	if s.pixels == nil {
		return mascot(plain, a.tint())
	}
	if plain {
		return []string{"            ", "            ", "   " + s.face + "    ", "            ", "            "}
	}
	return a.blocks(s.pixels, 20)
}
func (a appearance) blocks(pixels []string, width int) []string {
	colors := [256]int{' ': 16, 'h': 189, 'l': 141, 's': 223, 'd': 17, 'D': 60, 'N': 60, 'V': 98, 'r': 217, 'R': 167, 'B': 89, 'Y': 130, 'T': 30, 'c': 230, 'C': 180, 'x': a.ink(), 'p': 211, 'w': 231, 'y': 221, '#': 16, '.': 16}
	rows := make([]string, 0, len(pixels)/2)
	for y := 0; y < len(pixels); y += 2 {
		var row strings.Builder
		top, bottom := fmt.Sprintf("%-*s", width, pixels[y]), fmt.Sprintf("%-*s", width, pixels[y+1])
		colors[' '] = 16
		for x := range width {
			u, v := colors[top[x]], colors[bottom[x]]
			if u == 16 && v == 16 {
				row.WriteByte(' ')
				continue
			}
			fmt.Fprintf(&row, "\x1b[38;5;%d;48;5;%dm▀\x1b[0m", u, v)
		}
		rows = append(rows, row.String())
	}
	return rows
}
