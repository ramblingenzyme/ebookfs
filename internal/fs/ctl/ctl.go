package ctl

import "github.com/ramblingenzyme/ebookfs/internal/fs/vfile"

// ctlReadHint is all a read returns. A command's result goes to the log file,
// so there is nothing per-command here.
const ctlReadHint = "write a command line here to run it; read log for results and help for usage.\n"

// executor runs command lines against the library and logs what came of them.
type executor struct {
	lib    Library
	cmdLog *CommandLog
}

func NewCtlFile(lib Library, cmdLog *CommandLog) *vfile.Command {
	x := &executor{lib, cmdLog}

	return vfile.NewCommand("/ctl", func() string { return ctlReadHint }, func(line string) error {
		x.execute(line)
		return nil
	})
}
