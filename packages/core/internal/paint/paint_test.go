package paint

import (
	"testing"

	"github.com/jass/mojify/packages/core/internal/render"
)

type named struct {
	recipePainter
	name string
}

func TestPaintersAndRecipesByName(t *testing.T) {
	old := registry
	defer func() { registry = old }()
	registry = map[string]func(Options) render.Painter{}
	for _, n := range []string{"one", "two"} {
		Register(n, func(Options) render.Painter { return named{name: n} })
	}
	for ask, want := range map[string]string{"one": "one", "two": "two"} {
		p, err := New(ask, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if got := p.(named).name; got != want {
			t.Errorf("New(%q) paints with %q, want %q", ask, got, want)
		}
	}
	for _, name := range render.RecipePresetNames() {
		if p, err := New("recipe:"+name, Options{}); err != nil {
			t.Fatal(err)
		} else if _, ok := p.(recipePainter); !ok {
			t.Errorf("recipe:%s is %T, want render.Renderer", name, p)
		}
	}
}
