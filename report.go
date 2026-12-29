package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"
)

//go:embed assets/bold.ttf
var boldTTF []byte

type rgb [3]int

// Dark text on a light tint, so it reads in black and white too. The words always say the same as the colour.
var tints = map[string][2]rgb{
	"over":    {{253, 226, 223}, {155, 20, 12}},
	"ok":      {{221, 243, 228}, {10, 92, 44}},
	"under":   {{222, 236, 252}, {18, 74, 138}},
	"live":    {{255, 240, 204}, {112, 74, 0}},
	"change":  {{255, 240, 204}, {112, 74, 0}},
	"":        {{236, 236, 236}, {70, 70, 70}},
	"ignored": {{255, 255, 255}, {120, 120, 120}},
}

// pdf draws the service report on A4.
func (l ServiceLog) pdf() ([]byte, error) {
	const left, wide, bottom = 15.0, 180.0, 280.0
	p := fpdf.New("P", "mm", "A4", "")
	p.AddUTF8FontFromBytes("sans", "", labelTTF)
	p.AddUTF8FontFromBytes("sans", "B", boldTTF)
	p.SetMargins(left, 15, 15)
	p.SetAutoPageBreak(false, 0)
	p.SetTitle("Service report", true)
	day := l.Start.Format("Monday 2 January 2006, 3:04 PM")
	p.SetFooterFunc(func() {
		p.SetY(286)
		p.SetFont("sans", "", 8)
		p.SetTextColor(110, 110, 110)
		p.CellFormat(wide/2, 5, day, "", 0, "L", false, 0, "")
		p.CellFormat(wide/2, 5, fmt.Sprintf("Page %d", p.PageNo()), "", 0, "R", false, 0, "")
	})
	p.AddPage()
	text := func(style string, size float64, c rgb) {
		p.SetFont("sans", style, size)
		p.SetTextColor(c[0], c[1], c[2])
	}
	fill := func(c rgb) { p.SetFillColor(c[0], c[1], c[2]) }
	black, grey := rgb{20, 20, 20}, rgb{95, 95, 95}
	room := func(h float64) bool { // a new page if h doesn't fit
		if p.GetY()+h <= bottom {
			return false
		}
		p.AddPage()
		return true
	}
	heading := func(s string, first float64) {
		p.Ln(7)
		room(10 + first)
		text("B", 13, black)
		p.CellFormat(wide, 8, s, "", 1, "L", false, 0, "")
		p.Ln(1)
	}

	name := l.Name
	if name == "" {
		name = "Service"
	}
	text("B", 20, black)
	p.MultiCell(wide, 9, name, "", "L", false)
	text("", 11, grey)
	p.CellFormat(wide, 6, day, "", 1, "L", false, 0, "")
	if l.Says != "" {
		p.Ln(3)
		t := tints[l.Result]
		fill(t[0])
		text("B", 14, t[1])
		says := l.Says
		if l.Record {
			says = "Still recording when this was saved"
		}
		p.RoundedRect(left, p.GetY(), wide, 12, 2, "1234", "F")
		p.CellFormat(wide, 12, "   "+says, "", 1, "L", false, 0, "")
	}
	if l.Took > 0 {
		p.Ln(4)
		y := p.GetY()
		result, says := judge(l.Over)
		for i, v := range [][2]string{{"Planned", span(l.Planned)}, {"Took", span(l.Took)}, {"Difference", says}} {
			x := left + float64(i)*(wide/3)
			c := black
			if i == 2 {
				c = tints[result][1]
			}
			p.SetXY(x, y)
			text("", 9, grey)
			p.CellFormat(wide/3, 5, v[0], "", 2, "L", false, 0, "")
			text("B", 15, c)
			p.CellFormat(wide/3, 8, v[1], "", 2, "L", false, 0, "")
		}
		p.SetXY(left, y+13)
	}

	cols := []float64{24, 80, 22, 22, 32}
	head := func() {
		text("", 9, grey)
		for i, h := range []string{"Started", "Section", "Planned", "Took", "Result"} {
			align := "L"
			if i > 1 {
				align = "R"
			}
			p.CellFormat(cols[i], 6, h, "", 0, align, false, 0, "")
		}
		p.Ln(6)
	}
	section := func(title string, list []Segment) {
		if len(list) == 0 {
			return
		}
		heading(title, 20)
		head()
		for _, g := range list {
			p.SetFont("sans", "B", 11)
			names := p.SplitText(g.Label, cols[1]-4)
			p.SetFont("sans", "", 9)
			var songs, notes []string
			if g.Songs != "" {
				songs = p.SplitText(g.Songs, cols[1]-4)
			}
			for _, n := range g.Notes {
				notes = append(notes, p.SplitText(n, cols[1]-4)...)
			}
			h := 4 + 5.5*float64(len(names)) + 4.5*float64(len(songs)+len(notes))
			if room(h) {
				head()
			}
			y := p.GetY()
			t := tints[g.Result]
			p.SetDrawColor(215, 215, 215)
			p.Line(left, y, left+wide, y)
			fill(t[1])
			if !g.Gap {
				p.Rect(left, y+1.2, 1.4, h-2.4, "F")
			}
			c, bold := black, "B"
			if g.Gap {
				c, bold = grey, ""
			}
			cell := func(col int, style, s string, c rgb, align string) {
				x := left
				for _, w := range cols[:col] {
					x += w
				}
				p.SetXY(x, y+2)
				text(style, 11, c)
				p.CellFormat(cols[col], 5.5, s, "", 0, align, false, 0, "")
			}
			cell(0, "", "  "+hm(g.Start), grey, "L")
			for i, s := range names {
				p.SetXY(left+cols[0], y+2+5.5*float64(i))
				text(bold, 11, c)
				p.CellFormat(cols[1], 5.5, s, "", 0, "L", false, 0, "")
			}
			for i, s := range append(songs, notes...) {
				p.SetXY(left+cols[0], y+2+5.5*float64(len(names))+4.5*float64(i))
				c := grey
				if i >= len(songs) {
					c = tints["change"][1]
				}
				text("", 9, c)
				p.CellFormat(cols[1], 4.5, s, "", 0, "L", false, 0, "")
			}
			if !g.Gap {
				plan := span(g.Planned)
				if g.Until != "" {
					plan = g.Until
				} else if g.Planned == 0 {
					plan = ""
				}
				cell(2, "", plan, black, "R")
			}
			if !g.Unknown {
				cell(3, "", span(g.Took), c, "R")
			}
			if g.Says != "" {
				x := left + wide - cols[4] + 3
				fill(t[0])
				p.RoundedRect(x, y+1.6, cols[4]-3, 6.3, 1.5, "1234", "F")
				p.SetXY(x, y+2)
				size := 10.0
				for text("B", size, t[1]); p.GetStringWidth(g.Says) > cols[4]-6; text("B", size, t[1]) {
					size -= .5
				}
				p.CellFormat(cols[4]-3, 5.5, g.Says, "", 0, "C", false, 0, "")
			}
			p.SetXY(left, y+h)
		}
	}
	before, during := l.split()
	section("During the service", during)
	if len(l.Missed) > 0 && !l.Record {
		heading("No timer started", 6)
		text("", 11, black)
		p.MultiCell(wide, 5.5, strings.Join(l.Missed, ", "), "", "L", false)
	}
	section("Before the service", before)
	if len(l.Lines) > 0 {
		heading("What happened", 12)
		for _, n := range l.Lines {
			c := black
			if n.Kind == "change" || n.Kind == "ignored" {
				c = tints[n.Kind][1]
			}
			text("", 10, c)
			rows := p.SplitText(n.Text, wide-30)
			room(5.5 * float64(len(rows)))
			for i, s := range rows {
				if i == 0 {
					text("", 10, grey)
					p.CellFormat(30, 5.5, n.At.Format("3:04:05 PM"), "", 0, "L", false, 0, "")
				} else {
					p.CellFormat(30, 5.5, "", "", 0, "L", false, 0, "")
				}
				text("", 10, c)
				p.CellFormat(wide-30, 5.5, s, "", 1, "L", false, 0, "")
			}
		}
	}
	var b bytes.Buffer
	err := p.Output(&b)
	return b.Bytes(), err
}

func (l ServiceLog) split() (before, during []Segment) {
	for _, g := range l.Segments {
		if g.Before {
			before = append(before, g)
		} else {
			during = append(during, g)
		}
	}
	return
}
