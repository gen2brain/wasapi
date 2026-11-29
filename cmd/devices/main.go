//go:build windows

package main

import (
	"fmt"
	"os"

	"github.com/gen2brain/wasapi"
)

func main() {
	for _, flow := range []wasapi.Flow{wasapi.Render, wasapi.Capture} {
		def, err := wasapi.DefaultDevice(flow, wasapi.Console)
		if err != nil {
			fmt.Fprintf(os.Stderr, "default %s: %v\n", flow, err)
		}

		devs, err := wasapi.Devices(flow, wasapi.StateAll)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", flow, err)
			os.Exit(1)
		}

		fmt.Printf("%s:\n", flow)

		for _, d := range devs {
			mark := " "
			if d.ID == def.ID {
				mark = "*"
			}

			fmt.Printf(" %s %-50s %-12s %-12s %s\n", mark, d.Name, d.State, d.FormFactor, d.ID)
		}
	}
}
