package main

import (
	_ "embed"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
)

//go:embed assets/logo.svg
var logoSVGBytes []byte

var (
	logoSVGOnce   sync.Once
	logoSVGParsed *core.SVG
)

func aetherLogoSVG() *core.SVG {
	logoSVGOnce.Do(func() {
		logoSVGParsed = core.MustParseSVG(logoSVGBytes)
	})
	return logoSVGParsed
}

func logoMark(size core.Points, testID string) core.Node {
	return core.SVGView{
		TestID: testID,
		SVG:    aetherLogoSVG(),
		Label:  "以太之境 Logo",
		Style: core.Style{
			Width:  core.Pt(size),
			Height: core.Pt(size),
		},
	}
}
