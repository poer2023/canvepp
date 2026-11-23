package nsview

import (
	"sync"

	"github.com/ebitengine/purego"
)

type physicalInput struct {
	key    func(int32, uint16) bool
	button func(int32, uint32) bool
}

var graphicsInput = sync.OnceValue(func() physicalInput {
	var input physicalInput
	handle, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err == nil {
		purego.RegisterLibFunc(&input.key, handle, "CGEventSourceKeyState")
		purego.RegisterLibFunc(&input.button, handle, "CGEventSourceButtonState")
	}
	return input
})

func spacePressed() bool {
	key := graphicsInput().key
	return key != nil && key(0, 49)
}
func middlePressed() bool {
	button := graphicsInput().button
	return button != nil && button(0, 2)
}
