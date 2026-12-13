package service

import (
	"strings"
)

// sqlStatement is execute_sql's text, sorted: a read goes to DuckDB, a
// write to the space's SQLite database.
type sqlStatement struct {
	text string
	// verb is the statement's main keyword, upper case: SELECT, VALUES,
	// FROM, INSERT, UPDATE, DELETE, REPLACE, CREATE, ALTER or DROP.
	verb  string
	write bool
	// count is how many statements the text holds.
	count int
}

type sqlToken struct {
	word  string // upper case for a bare word; "" otherwise
	ident string // a word or quoted name, as written (unquoted)
	punct byte
	depth int
}

// sqlTokens reads SQL roughly: words, quoted names, strings (skipped),
// comments (skipped) and punctuation, with each token's paren depth. It
// is for sorting statements and spotting names, never for running them;
// the engines parse the SQL themselves.
func sqlTokens(text string) []sqlToken {
	var out []sqlToken
	depth := 0
	for i := 0; i < len(text); {
		c := text[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			i++
		case c == '-' && i+1 < len(text) && text[i+1] == '-':
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(text) && text[i+1] == '*':
			end := strings.Index(text[i+2:], "*/")
			if end < 0 {
				i = len(text)
			} else {
				i += end + 4
			}
		case c == '\'':
			i++
			for i < len(text) {
				if text[i] == '\'' {
					if i+1 < len(text) && text[i+1] == '\'' {
						i += 2
						continue
					}
					break
				}
				i++
			}
			i++
			out = append(out, sqlToken{punct: '\'', depth: depth})
		case c == '"' || c == '`' || c == '[':
			closing := c
			if c == '[' {
				closing = ']'
			}
			j := i + 1
			var b strings.Builder
			for j < len(text) {
				if text[j] == closing {
					if closing != ']' && j+1 < len(text) && text[j+1] == closing {
						b.WriteByte(closing)
						j += 2
						continue
					}
					break
				}
				b.WriteByte(text[j])
				j++
			}
			out = append(out, sqlToken{ident: b.String(), depth: depth})
			i = j + 1
		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80:
			j := i
			for j < len(text) && (text[j] == '_' || text[j] == '$' || text[j] >= 'a' && text[j] <= 'z' || text[j] >= 'A' && text[j] <= 'Z' || text[j] >= '0' && text[j] <= '9' || text[j] >= 0x80) {
				j++
			}
			w := text[i:j]
			out = append(out, sqlToken{word: strings.ToUpper(w), ident: w, depth: depth})
			i = j
		default:
			if c == '(' {
				depth++
			}
			out = append(out, sqlToken{punct: c, depth: depth})
			if c == ')' {
				depth--
			}
			i++
		}
	}
	return out
}

// sortSQL finds what kind of statement text is.
func sortSQL(text string) sqlStatement {
	st := sqlStatement{text: text}
	tokens := sqlTokens(text)
	var first []sqlToken
	inStatement := false
	for _, t := range tokens {
		// Any semicolon ends a statement, even inside parentheses: SQLite
		// allows none there outside trigger bodies, which are refused, so
		// unbalanced parentheses can't hide a second statement.
		if t.punct == ';' {
			inStatement = false
			continue
		}
		if !inStatement {
			st.count++
			inStatement = true
		}
		if st.count == 1 {
			first = append(first, t)
		}
	}
	if len(first) == 0 {
		return st
	}
	st.verb = first[0].word
	if st.verb == "WITH" {
		// The main verb is the first one outside the CTEs' parentheses.
		st.verb = ""
		for _, t := range first[1:] {
			if t.depth != 0 {
				continue
			}
			switch t.word {
			case "SELECT", "VALUES", "INSERT", "UPDATE", "DELETE", "REPLACE", "FROM":
				st.verb = t.word
			}
			if st.verb != "" {
				break
			}
		}
	}
	switch st.verb {
	case "INSERT", "UPDATE", "DELETE", "REPLACE", "CREATE", "ALTER", "DROP":
		st.write = true
	}
	return st
}

// checkSQLWrite refuses writes other than rows, tables and indexes, and
// any statement naming Metatrash's or SQLite's own tables.
func checkSQLWrite(st sqlStatement) error {
	if st.count != 1 {
		return problem(400, "sql_error", "SQL: send one statement at a time.")
	}
	tokens := sqlTokens(st.text)
	for _, t := range tokens {
		if t.ident != "" && hiddenTable(t.ident) {
			return problem(400, "sql_error", "SQL: names starting with _metatrash or sqlite_ are reserved.")
		}
		// A parameter (?, ?1, :name, @name, $name, #name) is never given a
		// value here, and SQLite reads some ($name(...)) differently from
		// sqlTokens, which could hide a second statement (0.142.0).
		switch t.punct {
		case '?', ':', '@', '$', '#':
			return problem(400, "sql_error", "SQL: parameters (?, :name, @name, $name) can't be used here; write the values into the statement.")
		}
	}
	words := []string{}
	for _, t := range tokens {
		if t.word != "" {
			words = append(words, t.word)
		}
		if len(words) == 4 {
			break
		}
	}
	at := func(i int) string {
		if i < len(words) {
			return words[i]
		}
		return ""
	}
	switch st.verb {
	case "CREATE":
		next := at(1)
		if next == "UNIQUE" {
			next = at(2)
		}
		if next != "TABLE" && next != "INDEX" {
			return problem(400, "sql_error", "SQL: CREATE makes a TABLE or an INDEX here (no temporary or virtual tables, views or triggers).")
		}
	case "DROP":
		if at(1) != "TABLE" && at(1) != "INDEX" {
			return problem(400, "sql_error", "SQL: DROP removes a TABLE or an INDEX here.")
		}
	case "ALTER":
		if at(1) != "TABLE" {
			return problem(400, "sql_error", "SQL: ALTER changes a TABLE.")
		}
	}
	return nil
}
