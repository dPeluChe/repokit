package rules

import (
	"bytes"
	"regexp"
)

// what a call takes, with a closure that calls something in it
const inParens = `\(([^()]|\(([^()]|\([^()]*\))*\))*\)`

var (
	// a Result that ends as a statement: as the value of something, `.ok()` is the way to ask for an Option
	dropped = regexp.MustCompile(`\blet _ = [^;]*?\([^;]*;|\.ok\(\)\s*;|\bif let Err\((?:ref |mut )*\w+\) = [^{;]*\{\s*\}|\bErr\((?:ref |mut )*\w+\)\s*=>\s*(\{\s*\}|\(\))`)
	// the error goes to the caller, or stops the program: only as the last call, since one before it is about something else
	told     = regexp.MustCompile(`(\?|\.unwrap\(\)|\.expect\s*` + inParens + `)\s*;$`)
	orElse   = regexp.MustCompile(`\.unwrap_or_else\s*(` + inParens + `)\s*;$`)
	arm      = regexp.MustCompile(`\bmatch\b`)
	isValue  = regexp.MustCompile(`^\s*(return|break|let|static|const)\b|^[^("]*[^=!<>]=[^=>]`)
	unitTest = regexp.MustCompile(`(?m)^#\[cfg\(test\)\]`)
	// what comes between a client and its send and gives the same client: a clone, a lock, a reference, a cell. A get
	// with something in it is a request
	sameValue = `(\s*\??\s*\.\s*(await|(cloned?|(as|by|to)_(ref|mut|deref|deref_mut|owned)|(try_)?borrow(_mut)?|((try|blocking)_)?(lock|read|write)(_owned)?|unwrap(_or(_else|_default)?)?|expect|ok|get_or_(try_)?init)\s*` + inParens + `|(get(_mut)?|load(_full)?|deref(_mut)?)\s*\(\s*\)))*\??`
	// nobody is listening any more: a channel has any name, and the clients that take the request as a value have a few
	toChannel = regexp.MustCompile(`\b(try_)?send\(\s*[^)\s]`)
	toClient  = regexp.MustCompile(`(?i)(client|http|agent|mailer|transport|api)(::(new|default))?\s*(\(\))?` + sameValue + `\s*\.\s*send\(`)
	// it is cleaning up, or it was set before
	harmlessRust = regexp.MustCompile(`\b(remove_(file|dir|dir_all)|kill|abort|close|shutdown|wait|join|spawn|emit(_to|_all)?|flush|try_init|dotenv|(from_)?(path|filename)|logout|show|hide|set_focus|ctrl_c|std(out|err)|ROLLBACK|ALTER TABLE)\b|\b(e?print|write)(ln)?!`)
)

// silentRust are the places where a Result goes away with no comment on its line or on the one before.
func silentRust(b []byte) (out [][]int) {
	if at := unitTest.FindIndex(b); at != nil {
		b = b[:at[0]]
	}
	for _, at := range dropped.FindAllIndex(b, -1) {
		from := at[0]
		if b[from] == '.' {
			if from = pastComments(b, statement(b, from)); isValue.Match(b[from:at[0]]) {
				continue
			}
		}
		line, tries := bytes.LastIndexByte(b[:from], '\n')+1, from
		if bytes.HasPrefix(b[from:], []byte("Err(")) {
			if all := arm.FindAllIndex(b[:from], -1); len(all) > 0 {
				tries = all[len(all)-1][0]
			}
		}
		call := b[tries:at[1]]
		if stops(b[from:at[1]]) || harmlessRust.Match(call) || toChannel.Match(call) && !toClient.Match(call) || explained(b, line, at[1], "//") {
			continue
		}
		out = append(out, []int{from, at[1]})
	}
	return out
}

// stops is a statement whose own error is not lost.
func stops(code []byte) bool {
	m := orElse.FindSubmatch(code)
	return told.Match(code) || m != nil && bytes.Contains(m[1], []byte("panic!("))
}

// statement is where the one that ends at i begins, over the closures and the arguments in it.
func statement(b []byte, i int) int {
	depth, last := 0, i
	for i--; i >= 0; i-- {
		switch b[i] {
		case ')', ']', '}':
			if b[i] == '}' && depth == 0 && b[last] != '.' && b[last] != '?' { // a block that ended before it
				return last
			}
			depth++
		case '(', '[', '{':
			if depth--; depth < 0 {
				return last
			}
		case ';':
			if depth == 0 {
				return last
			}
		case ' ', '\t', '\n':
			continue
		}
		last = i
	}
	return last
}

// pastComments leaves out the one at the end of the line before, which is about that line.
func pastComments(b []byte, i int) int {
	for bytes.HasPrefix(b[i:], []byte("//")) {
		end := bytes.IndexByte(b[i:], '\n')
		if end < 0 {
			return i
		}
		i += end
		i += len(b[i:]) - len(bytes.TrimLeft(b[i:], " \t\r\n"))
	}
	return i
}

// explained is a comment on the line, on the one before or in between; mark is how the language writes it.
func explained(b []byte, line, end int, mark string) bool {
	return said(b, line, end, b[line:end], mark)
}

// said is explained when only part of what is in between can hold the reason.
func said(b []byte, line, end int, between []byte, mark string) bool {
	rest := b[end:]
	if i := bytes.IndexByte(rest, '\n'); i >= 0 {
		rest = rest[:i]
	}
	before := bytes.TrimRight(b[:line], "\n")
	before = bytes.TrimSpace(before[bytes.LastIndexByte(before, '\n')+1:])
	return bytes.Contains(rest, []byte(mark)) || bytes.HasPrefix(before, []byte(mark)) || bytes.Contains(between, []byte(mark+" "))
}
