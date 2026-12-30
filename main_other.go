//go:build !windows

package main

import (
	"fmt"
	"os"
)

func elevated() bool { return false }

func closeLeftovers(string) int { return 0 }

// Not a product: lets the phone page be tested away from Windows.
func main() {
	path := "" // give one to keep the list and the service log
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	s := newStore(path)
	defer watchElvanto(s)()
	screens := func() []ScreenInfo { return []ScreenInfo{{1920, 1080, true}, {1920, 1080, false}} }
	go followLink(s, screens)
	l, p, err := listen(0)
	if err != nil {
		panic(err)
	}
	fmt.Println(p)
	serve(l, handler(s, screens))
}
