package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const buildLine = "//go:build spec"

func main() {
	problems, err := check(os.Args[1])
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	if len(problems) > 0 {
		fmt.Println(strings.Join(problems, "\n"))
		os.Exit(1)
	}
}

func check(dir string) ([]string, error) {
	var problems []string
	files := 0
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".go" {
			return err
		}
		files++
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		tagged := false
		for _, group := range file.Comments {
			for _, comment := range group.List {
				if comment.Text == buildLine && comment.Pos() < file.Package && !tagged {
					tagged = true
					continue
				}
				problems = append(problems, fmt.Sprintf("%s: unwanted comment %q", set.Position(comment.Pos()), comment.Text))
			}
		}
		if !tagged {
			problems = append(problems, fmt.Sprintf("%s: missing %q before the package clause", path, buildLine))
		}
		return nil
	})
	if err == nil && files == 0 {
		problems = append(problems, "no Go file under "+dir)
	}
	return problems, err
}
