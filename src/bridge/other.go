//go:build !windows

package main

import (
	"errors"
	"os/exec"
)

func prepare(*exec.Cmd)         {}
func pick() (any, error)        { return nil, errors.New("请使用系统文件夹选择器") }
func openDir(path string) error { return exec.Command("/usr/bin/open", path).Run() }
