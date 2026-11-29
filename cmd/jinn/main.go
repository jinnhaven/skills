package main

import (
	"github.com/jinnhaven/skills/internal/jinn"
	"os"
)

func main() { os.Exit(jinn.Execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }
