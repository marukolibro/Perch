package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared zero-idle-FPS transitions for Concept A (Tahoe Editorial).
// All Enter/Exit styles use constant attributes so MyGo animates them cleanly
// on the compositor without running reactive bindings at rest.
var (
	motionTree = ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}

	motionMicro = &ui.Transition{
		Colors:    true,
		Opacity:   true,
		Animation: ui.Animation{Duration: 130 * time.Millisecond, Ease: ui.EaseOut},
	}

	motionPanel = &ui.Transition{
		Opacity:      true,
		Pose:         true,
		ExitDuration: 100 * time.Millisecond,
		ExitEase:     ui.EaseOut,
	}

	motionToast = &ui.Transition{
		Opacity:      true,
		Pose:         true,
		ExitDuration: 110 * time.Millisecond,
		ExitEase:     ui.EaseOut,
	}
)

// panelMotionAttrs gives floating finders and Settings sheets a gentle spring
// entrance and crisp exit.
func panelMotionAttrs() s.Attr {
	return s.Of(
		ui.Animate(motionPanel),
		s.Enter(s.Opacity(0), s.Scale(0.97), s.Y(-6)),
		s.Exit(s.Opacity(0), s.Scale(0.98), s.Y(-4)),
	)
}

// toastMotionAttrs animates notification cards smoothly into the corner.
func toastMotionAttrs() s.Attr {
	return s.Of(
		ui.Animate(motionToast),
		s.Enter(s.Opacity(0), s.Scale(0.96), s.Y(8)),
		s.Exit(s.Opacity(0), s.Y(6)),
	)
}
