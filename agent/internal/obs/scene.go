package obs

import (
	"context"
	"errors"
	"fmt"
)

// GameInput is the input the agent owns in its scene: a game capture of the spectator window only.
const GameInput = "lmw-jeu"

// GameWindow selects the League game window ("title:class:exe"). With priority 2 (executable),
// OBS keeps the capture on League of Legends.exe even when the title differs.
const GameWindow = "League of Legends (TM) Client:RiotWindowClass:League of Legends.exe"

// gameCaptureSettings are applied on creation and enforced on every EnsureScene.
var gameCaptureSettings = map[string]any{
	"capture_mode": "window",
	"window":       GameWindow,
	"priority":     2,
}

// Inputs that capture the screen or a window: in the agent's scene they would put whatever is
// in front (another game, the desktop) into the stream, so EnsureScene hides them.
var screenCaptureKinds = map[string]bool{
	"game_capture": true, "window_capture": true, "monitor_capture": true,
}

// obs-websocket RequestStatus.ResourceNotFound.
const codeNotFound = 600

// RequestError is a request OBS answered with a failure status.
type RequestError struct {
	Type    string
	Code    int
	Comment string
}

func (e *RequestError) Error() string {
	return fmt.Sprintf("OBS %s: code %d %s", e.Type, e.Code, e.Comment)
}

func isNotFound(err error) bool {
	var re *RequestError
	return errors.As(err, &re) && re.Code == codeNotFound
}

// EnsureScene builds the agent's scene if anything is missing, and is safe to repeat: the scene,
// its game capture of the League window (fitted to the canvas), and no other screen capture
// visible in it. Sound is left to OBS's global desktop audio.
func (c *Client) EnsureScene(ctx context.Context, scene string) error {
	var list struct {
		Scenes []struct {
			SceneName string `json:"sceneName"`
		} `json:"scenes"`
	}
	if err := c.Request(ctx, "GetSceneList", nil, &list); err != nil {
		return err
	}
	found := false
	for _, s := range list.Scenes {
		found = found || s.SceneName == scene
	}
	if !found {
		if err := c.Request(ctx, "CreateScene", map[string]any{"sceneName": scene}, nil); err != nil {
			return err
		}
	}

	// The input: created inside the scene, or brought back to the window capture settings.
	var itemID int
	err := c.Request(ctx, "GetInputSettings", map[string]any{"inputName": GameInput}, nil)
	switch {
	case isNotFound(err):
		var created struct {
			SceneItemID int `json:"sceneItemId"`
		}
		if err := c.Request(ctx, "CreateInput", map[string]any{
			"sceneName": scene, "inputName": GameInput, "inputKind": "game_capture",
			"inputSettings": gameCaptureSettings, "sceneItemEnabled": true,
		}, &created); err != nil {
			return err
		}
		itemID = created.SceneItemID
	case err != nil:
		return err
	default:
		if err := c.Request(ctx, "SetInputSettings", map[string]any{
			"inputName": GameInput, "inputSettings": gameCaptureSettings, "overlay": true,
		}, nil); err != nil {
			return err
		}
	}

	var items struct {
		SceneItems []struct {
			SceneItemID int    `json:"sceneItemId"`
			SourceName  string `json:"sourceName"`
			InputKind   string `json:"inputKind"`
			Enabled     bool   `json:"sceneItemEnabled"`
		} `json:"sceneItems"`
	}
	if err := c.Request(ctx, "GetSceneItemList", map[string]any{"sceneName": scene}, &items); err != nil {
		return err
	}
	for _, it := range items.SceneItems {
		switch {
		case it.SourceName == GameInput:
			itemID = it.SceneItemID
			if !it.Enabled {
				if err := c.setItemEnabled(ctx, scene, it.SceneItemID, true); err != nil {
					return err
				}
			}
		case screenCaptureKinds[it.InputKind] && it.Enabled:
			if err := c.setItemEnabled(ctx, scene, it.SceneItemID, false); err != nil {
				return err
			}
		}
	}
	if itemID == 0 { // input exists (another scene) but not here
		var created struct {
			SceneItemID int `json:"sceneItemId"`
		}
		if err := c.Request(ctx, "CreateSceneItem", map[string]any{
			"sceneName": scene, "sourceName": GameInput, "sceneItemEnabled": true,
		}, &created); err != nil {
			return err
		}
		itemID = created.SceneItemID
	}

	// Fit the capture to the canvas whatever the game's resolution.
	var video struct {
		BaseWidth  float64 `json:"baseWidth"`
		BaseHeight float64 `json:"baseHeight"`
	}
	if err := c.Request(ctx, "GetVideoSettings", nil, &video); err != nil {
		return err
	}
	return c.Request(ctx, "SetSceneItemTransform", map[string]any{
		"sceneName": scene, "sceneItemId": itemID,
		"sceneItemTransform": map[string]any{
			"positionX": 0, "positionY": 0, "alignment": 5, // top left
			"boundsType": "OBS_BOUNDS_SCALE_INNER", "boundsAlignment": 0,
			"boundsWidth": video.BaseWidth, "boundsHeight": video.BaseHeight,
		},
	}, nil)
}

func (c *Client) setItemEnabled(ctx context.Context, scene string, id int, on bool) error {
	return c.Request(ctx, "SetSceneItemEnabled", map[string]any{
		"sceneName": scene, "sceneItemId": id, "sceneItemEnabled": on,
	}, nil)
}
