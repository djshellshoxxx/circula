//go:build ignore

// Offline, synthetic CPS-007 budget probe; no runtime integration.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"

	"github.com/djshellshoxxx/circula/internal/econ"
)

func main() {
	in := bufio.NewReader(os.Stdin)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	for {
		var b econ.Budget
		var op string
		var n int64
		if _, err := fmt.Fscan(in, &op, &b.Limit, &b.Committed, &b.Spent, &n); err != nil {
			if err == io.EOF {
				return
			}
			panic(err)
		}
		var err error
		switch op {
		case "reserve":
			err = b.Reserve(n)
		case "settle":
			err = b.Settle(n)
		case "release":
			err = b.Release(n)
		default:
			panic("unknown operation")
		}
		code := "ok"
		switch err {
		case nil:
		case econ.ErrInput:
			code = "input"
		case econ.ErrBudgetState:
			code = "state"
		case econ.ErrBudgetExhausted:
			code = "exhausted"
		default:
			panic(err)
		}
		fmt.Fprintln(out, code, b.Limit, b.Committed, b.Spent, b.Valid(), b.Remaining())
	}
}
