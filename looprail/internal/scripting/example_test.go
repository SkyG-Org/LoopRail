package scripting_test

import (
	"context"
	"fmt"
	"log"

	"github.com/SkyG-Org/LoopRail/looprail/internal/scripting"
)

func ExampleCompile() {
	script, err := scripting.Compile("rules/length.star", []byte("def main(input):\n    return len(input)\n"))
	if err != nil {
		log.Fatal(err)
	}
	res, err := script.Run(context.Background(), "abcd")
	if err != nil {
		log.Fatal(err)
	}
	out, err := res.JSON()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(out))
	// Output: 4
}
