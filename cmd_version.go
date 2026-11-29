package main

import "fmt"

func runVersionCommand(call commandCall) error {
	fmt.Fprintln(call.out, installedVersion())
	return nil
}
