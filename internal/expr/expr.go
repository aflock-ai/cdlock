// Package expr validates the closed ${{ }} expression grammar cdlock accepts.
//
// The grammar is deliberately small: context paths that cannot carry attacker
// text, comparison and boolean operators, literals, and success(). Anything
// else is refused rather than guessed at.
package expr

import (
	"strings"
	"unicode"
)

// Problem is one refusal inside an expression.
type Problem struct {
	Code    string
	Message string
}

// Ref is a context path the expression reads, e.g. needs.build.outputs.image.
type Ref []string

// Context says what the expression may read where it appears.
type Context struct {
	// AllowSecrets admits secrets.NAME (github profile, deploy job env/with only).
	AllowSecrets bool
}

// Find returns the bodies of every ${{ ... }} in s. An unterminated opener is
// returned as a body that fails validation.
func Find(s string) []string {
	var out []string
	for {
		i := strings.Index(s, "${{")
		if i < 0 {
			return out
		}
		rest := s[i+3:]
		j := strings.Index(rest, "}}")
		if j < 0 {
			out = append(out, unterminated)
			return out
		}
		out = append(out, rest[:j])
		s = rest[j+2:]
	}
}

const unterminated = "\x00unterminated"

// Validate checks one expression body and returns the refs it reads.
func Validate(body string, ctx Context) ([]Ref, []Problem) {
	if body == unterminated {
		return nil, []Problem{{"expression-syntax", "unterminated ${{"}}
	}
	toks, err := tokenize(body)
	if err != "" {
		return nil, []Problem{{"expression-syntax", err}}
	}
	var refs []Ref
	var probs []Problem
	depth := 0
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		switch t.kind {
		case tParen:
			if t.text == "(" {
				depth++
			} else {
				depth--
				if depth < 0 {
					return nil, []Problem{{"expression-syntax", "unbalanced parentheses"}}
				}
			}
		case tIdent:
			if i+1 < len(toks) && toks[i+1].kind == tParen && toks[i+1].text == "(" {
				if t.text == "success" && i+2 < len(toks) && toks[i+2].text == ")" {
					i += 2
					continue
				}
				probs = append(probs, Problem{"expression-unknown", "function " + t.text + "() is not in the subset; only success() is"})
				continue
			}
			switch t.text {
			case "true", "false", "null":
				continue
			}
			ref := Ref(strings.Split(t.text, "."))
			if p, ok := checkRef(ref, ctx); !ok {
				probs = append(probs, p)
				continue
			}
			refs = append(refs, ref)
		}
	}
	if depth != 0 {
		probs = append(probs, Problem{"expression-syntax", "unbalanced parentheses"})
	}
	return refs, probs
}

var githubAllowed = map[string]bool{
	"sha": true, "ref": true, "ref_name": true, "repository": true,
	"repository_id": true, "run_id": true, "run_attempt": true, "workflow": true,
}

var githubAttacker = map[string]bool{
	"event": true, "head_ref": true, "base_ref": true, "actor": true, "triggering_actor": true,
}

func checkRef(r Ref, ctx Context) (Problem, bool) {
	rest := strings.Join(r[1:], ".")
	switch r[0] {
	case "secrets":
		if ctx.AllowSecrets && len(r) == 2 {
			return Problem{}, true
		}
		return Problem{"secrets-reference", "secrets." + rest + ": jobs never read secrets here; a deploy environment's credentials are issued to its deploy steps, never to job code"}, false
	case "github":
		if len(r) == 2 && githubAllowed[r[1]] {
			return Problem{}, true
		}
		if len(r) >= 2 && githubAttacker[r[1]] {
			return Problem{"event-expression", "github." + rest + " can carry attacker-controlled text"}, false
		}
		return Problem{"expression-unknown", "github." + rest + " is not in the subset"}, false
	case "inputs", "vars", "env":
		if len(r) == 2 {
			return Problem{}, true
		}
	case "needs":
		if len(r) == 4 && r[2] == "outputs" || len(r) == 3 && r[2] == "result" {
			return Problem{}, true
		}
	case "steps":
		if len(r) == 4 && r[2] == "outputs" || len(r) == 3 && (r[2] == "outcome" || r[2] == "conclusion") {
			return Problem{}, true
		}
	}
	return Problem{"expression-unknown", strings.Join(r, ".") + " is not in the subset"}, false
}

type tokKind int

const (
	tIdent tokKind = iota
	tLit
	tOp
	tParen
)

type token struct {
	kind tokKind
	text string
}

func tokenize(s string) ([]token, string) {
	var out []token
	rs := []rune(s)
	for i := 0; i < len(rs); {
		c := rs[i]
		switch {
		case unicode.IsSpace(c):
			i++
		case c == '\'':
			j := i + 1
			for {
				if j >= len(rs) {
					return nil, "unterminated string literal"
				}
				if rs[j] == '\'' {
					if j+1 < len(rs) && rs[j+1] == '\'' {
						j += 2
						continue
					}
					break
				}
				j++
			}
			out = append(out, token{tLit, string(rs[i : j+1])})
			i = j + 1
		case unicode.IsDigit(c):
			j := i
			for j < len(rs) && (unicode.IsDigit(rs[j]) || rs[j] == '.') {
				j++
			}
			out = append(out, token{tLit, string(rs[i:j])})
			i = j
		case c == '(' || c == ')':
			out = append(out, token{tParen, string(c)})
			i++
		case c == ',':
			out = append(out, token{tOp, ","})
			i++
		case c == '=' || c == '!' || c == '&' || c == '|' || c == '<' || c == '>':
			if i+1 < len(rs) {
				switch two := string(rs[i : i+2]); two {
				case "==", "!=", "&&", "||", "<=", ">=":
					out = append(out, token{tOp, two})
					i += 2
					continue
				}
			}
			if c == '!' || c == '<' || c == '>' {
				out = append(out, token{tOp, string(c)})
				i++
				continue
			}
			return nil, "operator " + string(c) + " is not in the subset"
		case unicode.IsLetter(c) || c == '_':
			j := i
			for j < len(rs) && (unicode.IsLetter(rs[j]) || unicode.IsDigit(rs[j]) || rs[j] == '_' || rs[j] == '-' || rs[j] == '.') {
				j++
			}
			out = append(out, token{tIdent, strings.TrimSuffix(string(rs[i:j]), ".")})
			i = j
		default:
			return nil, "character " + string(c) + " is not in the subset (index access and wildcards are refused)"
		}
	}
	return out, ""
}
