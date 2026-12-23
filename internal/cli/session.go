package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/win"
)

const sessionCommand = "session"

const sessionUsage = "usage: winuse session"

var activeSession string

type sessionRequest struct {
	ID   json.RawMessage `json:"id"`
	Args []*string       `json:"args"`
}

type sessionResponse struct {
	ID   json.RawMessage `json:"id"`
	Exit int             `json:"exit"`
	jsonLine
}

type session struct {
	askHelper func() (*protocol.Response, error)
	refusal   *protocol.Response
}

func sessionCmd(args []string) int {
	if len(args) != 1 {
		fmt.Fprintf(os.Stderr, "winuse: session takes no arguments or flags: put them in each request's args\n%s\n", sessionUsage)
		return 2
	}
	s := &session{askHelper: askSessionMark}
	resp, err := s.askHelper()
	if err == nil && !resp.OK {
		err = &exitError{msg: resp.Err, hint: resp.Hint, code: 1}
	}
	if err != nil {
		reportError(os.Stderr, err)
		return ExitCode(err)
	}
	mark, helperNotes, _ := strings.Cut(resp.Out, "\n")
	os.Stderr.WriteString(helperNotes)
	activeSession = mark
	activeJSON = true
	return s.serve(os.Stdin, os.Stdout)
}

func nestedSessionCmd() int {
	fmt.Fprintf(os.Stderr, "winuse: a session cannot start another session: send the command itself as args\n%s\n", sessionUsage)
	return 2
}

func (s *session) serve(in io.Reader, out io.Writer) int {
	requests := bufio.NewReader(in)
	for {
		line, err := requests.ReadBytes('\n')
		if len(line) > 0 {
			if werr := protocol.WriteLine(out, s.answer(line)); werr != nil {
				fmt.Fprintf(os.Stderr, "winuse: writing a session response: %v\n", werr)
				return 1
			}
		}
		if err == io.EOF {
			return 0
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "winuse: reading a session request: %v\n", err)
			return 1
		}
	}
}

func (s *session) answer(line []byte) sessionResponse {
	id, args, err := parseSessionRequest(line)
	if err != nil {
		message := fmt.Sprintf("winuse: %v\n%s", err, `send one line such as {"id":1,"args":["click","4242","name:Save"]}`)
		return sessionResponse{ID: id, Exit: 2, jsonLine: jsonLineFor("", 2, "", message, nil)}
	}
	args, _, command := extractJSON(hoistGlobalFlags(args))
	code, answer := runForJSON(command, func() int {
		if err := s.check(); err != nil {
			reportError(os.Stderr, err)
			return ExitCode(err)
		}
		return runCommand(args)
	})
	return sessionResponse{ID: id, Exit: code, jsonLine: answer}
}

func parseSessionRequest(line []byte) (id json.RawMessage, args []string, err error) {
	var req sessionRequest
	if err := json.Unmarshal(line, &req); err != nil {
		return req.ID, nil, fmt.Errorf("the session request is not valid: %v", err)
	}
	if req.Args == nil {
		return req.ID, nil, errors.New("the session request has no args")
	}
	args = make([]string, len(req.Args))
	for i, arg := range req.Args {
		if arg == nil {
			return req.ID, nil, fmt.Errorf("the session request's args[%d] is null, not a string", i)
		}
		args[i] = *arg
	}
	return req.ID, args, nil
}

func (s *session) check() error {
	if s.refusal == nil {
		resp, err := s.askHelper()
		if err != nil {
			return err
		}
		if resp.OK {
			return nil
		}
		s.refusal = resp
	}
	return finish(s.refusal)
}

func askSessionMark() (*protocol.Response, error) {
	if !win.HasInputDesktop() {
		return nil, inputDesktopExitError()
	}
	client, err := DefaultClient()
	if err != nil {
		return nil, err
	}
	req, err := Request(protocol.SessionMarkCommand, nil)
	if err != nil {
		return nil, err
	}
	return client.Call(context.Background(), req)
}

func commandStdin() io.Reader {
	if activeSession != "" {
		return sessionStdin{}
	}
	return os.Stdin
}

type sessionStdin struct{}

func (sessionStdin) Read([]byte) (int, error) {
	return 0, errors.New("a winuse session reads its requests from stdin: put the text in args, or name a file")
}
