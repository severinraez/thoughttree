package runners

import (
	"maps"
	"slices"
)

// hostHue is the colour of the host runner, the blue the agent bar has
// always used.
const hostHue = "sky"

// paletteOrder is the order in which runners without a "color" get their
// hue, after host's sky (decided in 81ed729a). Pink comes second so that host
// and the second runner stay apart under red-green colour blindness, where
// sky and violet merge into the same blue.
var paletteOrder = []string{hostHue, "pink", "violet", "lime", "indigo", "orange", "teal"}

// Color is a runner's colour in the agent bar, as Tailwind classes (palette
// P1 of 81ed729a): the circle of a running agent, of an inactive one, the
// runner's name in text, and the context arc while running.
type Color struct {
	Hue string // the Tailwind hue name, such as "pink"
	// Active is the background of a running agent's circle, which has a
	// white initial: -500, or -600 for light hues such as lime.
	Active string
	// Inactive and InactiveText are an inactive agent's circle: -200 with
	// a -900 initial.
	Inactive     string
	InactiveText string
	// Text is the runner's name on white, as in the tooltip head: -700.
	Text string
	// Stroke is the context arc of a running agent: the shade of Active.
	Stroke string
	// Border is the dashed circle of an agent waiting for its runner, and
	// the frame of the runner's swatch: the shade of Active.
	Border string
}

// hues holds every hue a runner may name in "color". The class names are
// written out in full so that Tailwind, which scans the source for them,
// generates them.
var hues = map[string]Color{
	"red":     {Hue: "red", Active: "bg-red-500", Inactive: "bg-red-200", InactiveText: "text-red-900", Text: "text-red-700", Stroke: "stroke-red-500", Border: "border-red-500"},
	"orange":  {Hue: "orange", Active: "bg-orange-500", Inactive: "bg-orange-200", InactiveText: "text-orange-900", Text: "text-orange-700", Stroke: "stroke-orange-500", Border: "border-orange-500"},
	"amber":   {Hue: "amber", Active: "bg-amber-600", Inactive: "bg-amber-200", InactiveText: "text-amber-900", Text: "text-amber-700", Stroke: "stroke-amber-600", Border: "border-amber-600"},
	"yellow":  {Hue: "yellow", Active: "bg-yellow-600", Inactive: "bg-yellow-200", InactiveText: "text-yellow-900", Text: "text-yellow-700", Stroke: "stroke-yellow-600", Border: "border-yellow-600"},
	"lime":    {Hue: "lime", Active: "bg-lime-600", Inactive: "bg-lime-200", InactiveText: "text-lime-900", Text: "text-lime-700", Stroke: "stroke-lime-600", Border: "border-lime-600"},
	"green":   {Hue: "green", Active: "bg-green-500", Inactive: "bg-green-200", InactiveText: "text-green-900", Text: "text-green-700", Stroke: "stroke-green-500", Border: "border-green-500"},
	"emerald": {Hue: "emerald", Active: "bg-emerald-500", Inactive: "bg-emerald-200", InactiveText: "text-emerald-900", Text: "text-emerald-700", Stroke: "stroke-emerald-500", Border: "border-emerald-500"},
	"teal":    {Hue: "teal", Active: "bg-teal-500", Inactive: "bg-teal-200", InactiveText: "text-teal-900", Text: "text-teal-700", Stroke: "stroke-teal-500", Border: "border-teal-500"},
	"cyan":    {Hue: "cyan", Active: "bg-cyan-500", Inactive: "bg-cyan-200", InactiveText: "text-cyan-900", Text: "text-cyan-700", Stroke: "stroke-cyan-500", Border: "border-cyan-500"},
	"sky":     {Hue: "sky", Active: "bg-sky-500", Inactive: "bg-sky-200", InactiveText: "text-sky-900", Text: "text-sky-700", Stroke: "stroke-sky-500", Border: "border-sky-500"},
	"blue":    {Hue: "blue", Active: "bg-blue-500", Inactive: "bg-blue-200", InactiveText: "text-blue-900", Text: "text-blue-700", Stroke: "stroke-blue-500", Border: "border-blue-500"},
	"indigo":  {Hue: "indigo", Active: "bg-indigo-500", Inactive: "bg-indigo-200", InactiveText: "text-indigo-900", Text: "text-indigo-700", Stroke: "stroke-indigo-500", Border: "border-indigo-500"},
	"violet":  {Hue: "violet", Active: "bg-violet-500", Inactive: "bg-violet-200", InactiveText: "text-violet-900", Text: "text-violet-700", Stroke: "stroke-violet-500", Border: "border-violet-500"},
	"purple":  {Hue: "purple", Active: "bg-purple-500", Inactive: "bg-purple-200", InactiveText: "text-purple-900", Text: "text-purple-700", Stroke: "stroke-purple-500", Border: "border-purple-500"},
	"fuchsia": {Hue: "fuchsia", Active: "bg-fuchsia-500", Inactive: "bg-fuchsia-200", InactiveText: "text-fuchsia-900", Text: "text-fuchsia-700", Stroke: "stroke-fuchsia-500", Border: "border-fuchsia-500"},
	"pink":    {Hue: "pink", Active: "bg-pink-500", Inactive: "bg-pink-200", InactiveText: "text-pink-900", Text: "text-pink-700", Stroke: "stroke-pink-500", Border: "border-pink-500"},
	"rose":    {Hue: "rose", Active: "bg-rose-500", Inactive: "bg-rose-200", InactiveText: "text-rose-900", Text: "text-rose-700", Stroke: "stroke-rose-500", Border: "border-rose-500"},
}

func hueColor(name string) (Color, bool) {
	c, ok := hues[name]
	return c, ok
}

func mustHue(name string) Color {
	c, ok := hues[name]
	if !ok {
		panic("runners: unknown hue " + name)
	}
	return c
}

func hueNames() []string {
	return slices.Sorted(maps.Keys(hues))
}

// palette hands out hues in paletteOrder after host's, skipping the ones
// that runners have set with "color". Once all are taken it starts again.
type palette struct {
	free []string
	i    int
}

func newPalette(taken []Color) *palette {
	var free []string
	for _, h := range paletteOrder[1:] {
		if !slices.ContainsFunc(taken, func(c Color) bool { return c.Hue == h }) {
			free = append(free, h)
		}
	}
	if len(free) == 0 {
		free = paletteOrder[1:]
	}
	return &palette{free: free}
}

func (p *palette) next() Color {
	c := mustHue(p.free[p.i%len(p.free)])
	p.i++
	return c
}
