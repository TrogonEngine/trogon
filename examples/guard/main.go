// Command guard prints a small story: a guard patrols, hears a noise and looks
// for it, sees the player, chases, loses them, searches and goes back. The
// tree is in guard.json.
package main

import (
	"flag"
	"fmt"
	"log"
)

func main() {
	seconds := flag.Int("seconds", 50, "how long to run")
	verbose := flag.Bool("board", false, "print the blackboard at each change")
	flag.Parse()
	s, err := NewSim(1, 1)
	if err != nil {
		log.Fatal(err)
	}
	last := ""
	for range *seconds * rate {
		if err := s.Step(); err != nil {
			log.Fatal(err)
		}
		if doing := s.Doing(0); doing != "" && doing != last {
			last = doing
			at := s.Guards[0].Legs.At
			fmt.Printf("%5.1f s  %-12s at (%.1f, %.1f)\n", float64(s.Now)/rate, doing, at[0], at[2])
			if *verbose {
				fmt.Print(s.Dump(0))
			}
		}
	}
	if err := s.Close(); err != nil {
		log.Fatal(err)
	}
}
