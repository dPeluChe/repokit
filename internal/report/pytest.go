package report

import (
	"regexp"
	"strings"
)

var (
	pyTest  = regexp.MustCompile(`^_+ (.+?) _+$`) // one on each side when the name is long
	pyGap   = regexp.MustCompile(`^_( _)+$`)
	pyPart  = regexp.MustCompile(`^(?:=+ .+ =+|-+ Captured .+ -+)$`)
	pyWhy   = regexp.MustCompile(`^E(\s{2,})(\S.*)$`)
	pyFile  = regexp.MustCompile(`^E(\s{2,})File "(.+)", line (\d+)$`)
	pyAt    = regexp.MustCompile(`^(\S[^:]*):(\d+)(?:: (.+)|:)?$`)
	pyFrame = regexp.MustCompile(`^in \S+$`)
)

// pytest puts a failure together from its lines. A long traceback says the reason and then the
// place; a short one, which import errors always have, says the places and then the reason.
type pytest struct {
	test, why string
	at        *finding // the last place of a short traceback
	deep      int      // how far in the code of a SyntaxError is: its reason comes after, less far in
}

// read says whether the line is pytest's own, and the failure that it completes.
func (p *pytest) read(line string) (found *finding, own bool) {
	if pyPart.MatchString(line) {
		*p = pytest{}
		return nil, true
	}
	if pyGap.MatchString(line) { // a long part follows
		p.at = nil
		return nil, true
	}
	if m := pyTest.FindStringSubmatch(line); m != nil {
		*p = pytest{test: m[1]}
		return nil, true
	}
	if p.test == "" {
		return nil, false
	}
	if m := pyFile.FindStringSubmatch(line); m != nil {
		p.at, p.why, p.deep = &finding{File: m[2], Line: m[3]}, "", len(m[1])
		return nil, true
	}
	if m := pyWhy.FindStringSubmatch(line); m != nil {
		if p.why != "" || p.deep > 0 && len(m[1]) >= p.deep {
			return nil, true
		}
		p.why, p.deep = m[2], 0
		if p.at != nil {
			found = p.failure(p.at.File, p.at.Line)
		}
		return found, true
	}
	if m := pyAt.FindStringSubmatch(line); m != nil {
		if pyFrame.MatchString(m[3]) {
			p.at, p.why = &finding{File: m[1], Line: m[2]}, ""
			return nil, true
		}
		if p.why != "" && p.at == nil {
			found = p.failure(m[1], m[2])
		}
		p.why, p.at = "", nil
		return found, true
	}
	return nil, strings.ContainsAny(line[:min(len(line), 1)], " >") // the code of the test
}

func (p *pytest) failure(file, line string) *finding {
	return &finding{File: file, Line: line, Msg: p.test + ": " + p.why}
}
