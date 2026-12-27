//go:build !windows

package main

import "fmt"

// Not a product: lets the phone page be tested away from Windows.
func main() {
	s := newStore("")
	l, p, err := listen(0)
	if err != nil {
		panic(err)
	}
	fmt.Println(p)
	serve(l, handler(s, func() []ScreenInfo { return []ScreenInfo{{1920, 1080, true}, {1920, 1080, false}} }))
}
