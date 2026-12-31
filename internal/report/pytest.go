package report

import (
	"cmp"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	pyPart  = regexp.MustCompile(`^=+ (?:ERRORS|FAILURES) =+$`)
	pyEnd   = regexp.MustCompile(`^(?:=+ (?:X?PASSES|XFAILURES|warnings summary.*|slowest .*|short test summary info) =+|(?:=+ )?\d+ (?:failed|passed|errors?)\b.* in \d.*)$`)
	pyTest  = regexp.MustCompile(`^_+ (.+?) _+$`)
	pyGap   = regexp.MustCompile(`^_( _)+$`)
	pyOut   = regexp.MustCompile(`^-+ Captured .+ -+$`)
	pyWhy   = regexp.MustCompile(`^E(\s{2,})(\S.*)$`)
	pyFile  = regexp.MustCompile(`^(?:E(\s{2,})|  )File "(.+)", line (\d+)(?:, in .+)?$`)
	pyAt    = regexp.MustCompile(`^(\S[^:]*):(\d+)(?:: (.+)|:)?$`)
	pyFrame = regexp.MustCompile(`^in \S+$`)
)

// pytest puts a failure together from its lines. A long traceback says the reason and then the
// place; a short one, which import errors always have, says the places and then the reason.
// Every heading gives a failure, also one whose lines say neither.
type pytest struct {
	width           int // of the lines that pytest draws; 0 outside its failures
	test, why, last string
	at              *finding // the last place of a short traceback
	deep            int      // how far in the code of a SyntaxError is: its reason comes after, less far in
	told, printed   bool     // printed: what follows is what the test printed
}

// read says whether the line is pytest's own, and the failure that it completes.
func (p *pytest) read(line string) (found *finding, own bool) {
	if pyPart.MatchString(line) {
		found, *p = p.end(), pytest{width: len(line)}
		return found, true
	}
	if p.width == 0 {
		return nil, false
	}
	if pyEnd.MatchString(line) {
		found, *p = p.end(), pytest{}
		return found, true
	}
	if test := p.heading(line); test != "" {
		found, *p = p.end(), pytest{width: p.width, test: test}
		return found, true
	}
	if p.test == "" { // --tb=line has no headings
		return nil, false
	}
	if !p.printed {
		found = p.body(line)
	}
	return found, true
}

// heading is the name of the test, if the line is as wide as pytest draws them, or wider for a long name.
func (p *pytest) heading(line string) string {
	m := pyTest.FindStringSubmatch(line)
	if m == nil || pyGap.MatchString(line) {
		return ""
	}
	if n := utf8.RuneCountInString(line); n == p.width || n > p.width && n == utf8.RuneCountInString(m[1])+4 {
		return m[1]
	}
	return ""
}

func (p *pytest) body(line string) *finding {
	if pyOut.MatchString(line) {
		p.printed = true
	} else if pyGap.MatchString(line) { // a long part follows
		p.at = nil
	} else if m := pyFile.FindStringSubmatch(line); m != nil {
		p.at, p.why, p.deep = &finding{File: m[2], Line: m[3]}, "", len(m[1])
	} else if m := pyWhy.FindStringSubmatch(line); m != nil {
		if p.why == "" && (p.deep == 0 || len(m[1]) < p.deep) {
			p.why, p.deep = m[2], 0
			if p.at != nil {
				return p.failure(p.at, p.why)
			}
		}
	} else if m := pyAt.FindStringSubmatch(line); m != nil {
		at, why, given := &finding{File: m[1], Line: m[2]}, cmp.Or(p.why, m[3]), p.why != "" && p.at != nil
		p.why, p.at = "", nil
		if pyFrame.MatchString(m[3]) {
			p.at = at
		} else if why != "" && !given {
			return p.failure(at, why)
		}
	} else if line != "" && !strings.ContainsAny(line[:1], " >") {
		p.last = line
	}
	return nil
}

// end gives the failure of a heading that had none yet: a strict xfail that passes, or --tb=native.
func (p *pytest) end() *finding {
	if p.test == "" || p.told {
		return nil
	}
	return p.failure(cmp.Or(p.at, &finding{}), cmp.Or(p.why, p.last, "failed"))
}

func (p *pytest) failure(at *finding, why string) *finding {
	p.told = true
	return &finding{File: at.File, Line: at.Line, Msg: p.test + ": " + why}
}
