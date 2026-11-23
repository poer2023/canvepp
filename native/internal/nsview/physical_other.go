//go:build !windows && !darwin

package nsview

func spacePressed() bool  { return false }
func middlePressed() bool { return false }
