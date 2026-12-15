package obs

import (
	"context"
	"testing"
	"time"
)

type fakeItem struct {
	id      int
	source  string
	enabled bool
	bounds  string
}

// sceneWorld is the scene state of the fake OBS.
type sceneWorld struct {
	scenes  map[string][]*fakeItem
	inputs  map[string]map[string]any // settings by input name
	kinds   map[string]string
	nextID  int
	created int // CreateInput + CreateScene + CreateSceneItem calls
}

func newWorld() *sceneWorld {
	return &sceneWorld{scenes: map[string][]*fakeItem{}, inputs: map[string]map[string]any{}, kinds: map[string]string{}}
}

func (w *sceneWorld) add(scene, source string) int {
	w.nextID++
	w.scenes[scene] = append(w.scenes[scene], &fakeItem{id: w.nextID, source: source, enabled: true})
	return w.nextID
}

func (w *sceneWorld) item(scene string, id float64) *fakeItem {
	for _, it := range w.scenes[scene] {
		if it.id == int(id) {
			return it
		}
	}
	return nil
}

func (w *sceneWorld) handle(t string, d map[string]any) (map[string]any, int) {
	scene, _ := d["sceneName"].(string)
	switch t {
	case "GetSceneList":
		var l []map[string]any
		for n := range w.scenes {
			l = append(l, map[string]any{"sceneName": n})
		}
		return map[string]any{"scenes": l}, 100
	case "CreateScene":
		w.created++
		w.scenes[scene] = nil
		return nil, 100
	case "GetInputSettings":
		s, ok := w.inputs[d["inputName"].(string)]
		if !ok {
			return nil, 600
		}
		return map[string]any{"inputSettings": s}, 100
	case "CreateInput":
		w.created++
		n := d["inputName"].(string)
		w.inputs[n] = d["inputSettings"].(map[string]any)
		w.kinds[n] = d["inputKind"].(string)
		return map[string]any{"sceneItemId": w.add(scene, n)}, 100
	case "SetInputSettings":
		n := d["inputName"].(string)
		for k, v := range d["inputSettings"].(map[string]any) {
			w.inputs[n][k] = v
		}
		return nil, 100
	case "GetSceneItemList":
		var l []map[string]any
		for _, it := range w.scenes[scene] {
			l = append(l, map[string]any{"sceneItemId": it.id, "sourceName": it.source,
				"inputKind": w.kinds[it.source], "sceneItemEnabled": it.enabled})
		}
		return map[string]any{"sceneItems": l}, 100
	case "SetSceneItemEnabled":
		w.item(scene, d["sceneItemId"].(float64)).enabled = d["sceneItemEnabled"].(bool)
		return nil, 100
	case "CreateSceneItem":
		w.created++
		return map[string]any{"sceneItemId": w.add(scene, d["sourceName"].(string))}, 100
	case "GetVideoSettings":
		return map[string]any{"baseWidth": 1920, "baseHeight": 1080}, 100
	case "SetSceneItemTransform":
		tr := d["sceneItemTransform"].(map[string]any)
		w.item(scene, d["sceneItemId"].(float64)).bounds = tr["boundsType"].(string)
		return nil, 100
	}
	return nil, 204
}

func ensure(t *testing.T, w *sceneWorld) {
	t.Helper()
	c := New(start(t, &fakeOBS{world: w}), "")
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.EnsureScene(ctx, "Spectateur"); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureSceneFromScratch(t *testing.T) {
	w := newWorld()
	w.scenes["Scène"] = nil // fresh OBS
	ensure(t, w)

	items := w.scenes["Spectateur"]
	if len(items) != 1 || items[0].source != GameInput || !items[0].enabled || items[0].bounds != "OBS_BOUNDS_SCALE_INNER" {
		t.Fatalf("scene %+v", items)
	}
	if w.kinds[GameInput] != "game_capture" || w.inputs[GameInput]["capture_mode"] != "window" ||
		w.inputs[GameInput]["window"] != GameWindow {
		t.Fatalf("input %v %v", w.kinds, w.inputs)
	}

	created := w.created
	ensure(t, w) // idempotent
	if w.created != created || len(w.scenes["Spectateur"]) != 1 {
		t.Fatalf("second run created %d, scene %+v", w.created-created, w.scenes["Spectateur"])
	}
}

func TestEnsureSceneFixesHandMadeScene(t *testing.T) {
	// Scene set up by hand: a fullscreen game capture, plus an overlay to keep.
	w := newWorld()
	w.kinds["Capture de jeu"], w.inputs["Capture de jeu"] = "game_capture", map[string]any{}
	w.kinds["Logo"], w.inputs["Logo"] = "image_source", map[string]any{}
	w.add("Spectateur", "Capture de jeu")
	w.add("Spectateur", "Logo")
	// The agent's input left in another scene, in fullscreen mode.
	w.kinds[GameInput], w.inputs[GameInput] = "game_capture", map[string]any{"capture_mode": "any_fullscreen"}
	w.add("Autre", GameInput)

	ensure(t, w)
	state := map[string]bool{}
	for _, it := range w.scenes["Spectateur"] {
		state[it.source] = it.enabled
	}
	if !state[GameInput] || state["Capture de jeu"] || !state["Logo"] {
		t.Fatalf("visibility %v", state)
	}
	if w.inputs[GameInput]["capture_mode"] != "window" {
		t.Fatalf("settings %v", w.inputs[GameInput])
	}
}
