//go:build ignore

// Deterministic brand asset generator for MemPFZ using Go stdlib only.
// Run from repo root: go run ./assets/brand/gen.go
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

func main() {
	outDir := "assets/brand"
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fatalf("mkdir %s: %v", outDir, err)
	}

	if err := os.WriteFile(filepath.Join(outDir, "mempfz-logo.svg"), []byte(logoSVG(true)), 0o644); err != nil {
		fatalf("write logo svg: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "mempfz-icon-dark.svg"), []byte(iconSVG(true)), 0o644); err != nil {
		fatalf("write dark icon svg: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "mempfz-icon-light.svg"), []byte(iconSVG(false)), 0o644); err != nil {
		fatalf("write light icon svg: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "favicon.svg"), []byte(iconSVG(true)), 0o644); err != nil {
		fatalf("write favicon svg: %v", err)
	}

	dark512 := renderIconPNG(512, true)
	if err := writePNG(filepath.Join(outDir, "mempfz-icon-512.png"), dark512); err != nil {
		fatalf("write 512 png: %v", err)
	}
	if err := writePNG(filepath.Join(outDir, "mempfz-icon-dark-512.png"), dark512); err != nil {
		fatalf("write dark 512 png: %v", err)
	}

	light512 := renderIconPNG(512, false)
	if err := writePNG(filepath.Join(outDir, "mempfz-icon-light-512.png"), light512); err != nil {
		fatalf("write light 512 png: %v", err)
	}

	icon32 := renderIconPNG(32, true)
	if err := writePNG(filepath.Join(outDir, "favicon-32.png"), icon32); err != nil {
		fatalf("write favicon-32 png: %v", err)
	}
	if err := writeICO(filepath.Join(outDir, "favicon.ico"), icon32); err != nil {
		fatalf("write favicon.ico: %v", err)
	}

	fmt.Println("Generated MemPFZ brand assets in", outDir)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func iconSVG(dark bool) string {
	bg := "#0F172A"
	border := "#1E293B"
	fg := "#F8FAFC"
	accent := "#38BDF8"
	node := "#818CF8"
	if !dark {
		bg = "#F8FAFC"
		border = "#CBD5E1"
		fg = "#0F172A"
		accent = "#0284C7"
		node = "#4F46E5"
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512" width="512" height="512" role="img" aria-label="MemPFZ icon">
  <rect x="24" y="24" width="464" height="464" rx="104" fill="%s" stroke="%s" stroke-width="12"/>
  <path d="M128 368V152h52l76 112 76-112h52v216h-48V232l-66 96h-28l-66-96v136h-48z" fill="%s"/>
  <circle cx="256" cy="124" r="22" fill="%s"/>
  <circle cx="154" cy="124" r="14" fill="%s"/>
  <circle cx="358" cy="124" r="14" fill="%s"/>
  <path d="M168 124h66M278 124h66" stroke="%s" stroke-width="8" stroke-linecap="round"/>
</svg>
`, bg, border, fg, accent, node, node, node)
}

func logoSVG(dark bool) string {
	bg := "#0F172A"
	fg := "#F8FAFC"
	sub := "#94A3B8"
	accent := "#38BDF8"
	node := "#818CF8"
	if !dark {
		bg = "#F8FAFC"
		fg = "#0F172A"
		sub = "#475569"
		accent = "#0284C7"
		node = "#4F46E5"
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 160" width="640" height="160" role="img" aria-label="MemPFZ logo">
  <rect x="8" y="8" width="144" height="144" rx="32" fill="%s"/>
  <path d="M36 116V52h18l26 38 26-38h18v64h-16V76l-22 32h-12L52 76v40H36z" fill="#F8FAFC"/>
  <circle cx="80" cy="38" r="7" fill="%s"/>
  <circle cx="48" cy="38" r="5" fill="%s"/>
  <circle cx="112" cy="38" r="5" fill="%s"/>
  <text x="180" y="92" font-family="ui-sans-serif, system-ui, -apple-system, sans-serif" font-size="56" font-weight="700" fill="%s" letter-spacing="-1">MemPFZ</text>
  <text x="182" y="124" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="18" fill="%s">Shared Project Memory</text>
</svg>
`, bg, accent, node, node, fg, sub)
}

func renderIconPNG(size int, dark bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	bg := color.NRGBA{0x0F, 0x17, 0x2A, 0xFF}
	border := color.NRGBA{0x1E, 0x29, 0x3B, 0xFF}
	fg := color.NRGBA{0xF8, 0xFA, 0xFC, 0xFF}
	accent := color.NRGBA{0x38, 0xBD, 0xF8, 0xFF}
	node := color.NRGBA{0x81, 0x8C, 0xF8, 0xFF}
	if !dark {
		bg = color.NRGBA{0xF8, 0xFA, 0xFC, 0xFF}
		border = color.NRGBA{0xCB, 0xD5, 0xE1, 0xFF}
		fg = color.NRGBA{0x0F, 0x17, 0x2A, 0xFF}
		accent = color.NRGBA{0x02, 0x84, 0xC7, 0xFF}
		node = color.NRGBA{0x4F, 0x46, 0xE5, 0xFF}
	}

	s := float64(size) / 512.0
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			px := (float64(x) + 0.5) / s
			py := (float64(y) + 0.5) / s
			if !inRoundedRect(px, py, 24, 24, 464, 464, 104) {
				continue
			}
			c := bg
			if !inRoundedRect(px, py, 36, 36, 440, 440, 92) {
				c = border
			}
			if inMonogramM(px, py) {
				c = fg
			}
			if dist(px, py, 256, 124) <= 22 {
				c = accent
			} else if dist(px, py, 154, 124) <= 14 || dist(px, py, 358, 124) <= 14 {
				c = node
			} else if py >= 120 && py <= 128 && ((px >= 168 && px <= 234) || (px >= 278 && px <= 344)) {
				c = node
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func inRoundedRect(px, py, rx, ry, w, h, r float64) bool {
	if px < rx || px > rx+w || py < ry || py > ry+h {
		return false
	}
	cx := math.Max(rx+r, math.Min(px, rx+w-r))
	cy := math.Max(ry+r, math.Min(py, ry+h-r))
	return dist(px, py, cx, cy) <= r
}

func inMonogramM(px, py float64) bool {
	if py < 152 || py > 368 {
		return false
	}
	// Left vertical bar: x in [128, 176]
	if px >= 128 && px <= 176 {
		return true
	}
	// Right vertical bar: x in [336, 384]
	if px >= 336 && px <= 384 {
		return true
	}
	// Left diagonal from (176, 152) to (256, 264), width 46
	if py <= 328 && px >= 160 && px <= 262 {
		t := (py - 152) / (264 - 152)
		cx := 160 + t*(256-160)
		if math.Abs(px-cx) <= 23 {
			return true
		}
	}
	// Right diagonal from (336, 152) to (256, 264), width 46
	if py <= 328 && px >= 250 && px <= 352 {
		t := (py - 152) / (264 - 152)
		cx := 352 - t*(352-256)
		if math.Abs(px-cx) <= 23 {
			return true
		}
	}
	return false
}

func dist(x1, y1, x2, y2 float64) float64 {
	return math.Hypot(x1-x2, y1-y2)
}

func writePNG(path string, img image.Image) error {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// writeICO writes a single-entry ICO containing a 32x32 PNG payload.
func writeICO(path string, img image.Image) error {
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		return err
	}
	pngBytes := pngBuf.Bytes()

	var ico bytes.Buffer
	// ICONDIR: reserved(2)=0, type(2)=1, count(2)=1
	_ = binary.Write(&ico, binary.LittleEndian, uint16(0))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	// ICONDIRENTRY: w(1)=32, h(1)=32, colors(1)=0, res(1)=0, planes(2)=1, bpp(2)=32, size(4), offset(4)=22
	ico.WriteByte(32)
	ico.WriteByte(32)
	ico.WriteByte(0)
	ico.WriteByte(0)
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(32))
	_ = binary.Write(&ico, binary.LittleEndian, uint32(len(pngBytes)))
	_ = binary.Write(&ico, binary.LittleEndian, uint32(22))
	ico.Write(pngBytes)
	return os.WriteFile(path, ico.Bytes(), 0o644)
}
