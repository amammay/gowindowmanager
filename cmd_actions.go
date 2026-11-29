package main

import "fmt"

func runActionsCommand(call commandCall) error {
	fmt.Fprint(call.out, FormatActionList())
	return nil
}
