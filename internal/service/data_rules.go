package service

import (
	"context"
	"fmt"

	"metatrash.com/metatrash/extension"
)

// Database rules (Core 0.114.0). An extension may narrow what the space
// databases allow in an owner's spaces (extension.Hooks.DatabaseRules):
// turn them off, allow fewer databases or smaller ones, and stop agents
// changing tables or writing at all. Company organisations use it for
// Enterprise rules. Core asks once per database request; spaces that
// aren't owned, and owners no extension has rules for, keep Core's own.

// dbRules are the database rules for one space, with Core's limits filled
// in.
type dbRules struct {
	extension.DatabaseRules
	maxDatabases int
	maxBytes     int64
}

func (s *Service) databaseRules(ctx context.Context, r *repository) (dbRules, error) {
	out := dbRules{maxDatabases: maxSpaceDatabases, maxBytes: maxDatabaseBytes}
	if r == nil || !r.owned || len(s.gates.databases) == 0 {
		return out, nil
	}
	owner := s.repositoryOwner(r)
	if owner == "" {
		return out, nil
	}
	for _, hook := range s.gates.databases {
		got, err := hook(ctx, owner)
		if err := gateAnswer("database rules", owner, err); err != nil {
			return out, err
		}
		out.Off = out.Off || got.Off
		out.AgentNoSchema = out.AgentNoSchema || got.AgentNoSchema
		out.AgentReadOnly = out.AgentReadOnly || got.AgentReadOnly
		if got.MaxDatabases > 0 && got.MaxDatabases < out.maxDatabases {
			out.maxDatabases = got.MaxDatabases
		}
		if got.MaxBytes > 0 && got.MaxBytes < out.maxBytes {
			out.maxBytes = got.MaxBytes
		}
	}
	// SQLite counts pages: keep the cap a whole number of them, at least one.
	if out.maxBytes < 4096 {
		out.maxBytes = 4096
	}
	out.maxBytes -= out.maxBytes % 4096
	return out, nil
}

// databasesOff is the refusal while the owner's rules turn databases off.
func databasesOff() *Error {
	return problem(403, "databases_off", "SQL: databases are turned off for this space by its organisation's rules. Files in the space can still be read as data sources.")
}

// checkAgentWrite applies the agent rules to a change an agent makes.
func (rules dbRules) checkAgentWrite(stmt sqlStatement) error {
	if rules.AgentReadOnly {
		return problem(403, "agent_read_only", "SQL: this space's organisation lets agents read its databases but not change them. A person can make the change.")
	}
	if rules.AgentNoSchema && (stmt.verb == "CREATE" || stmt.verb == "ALTER" || stmt.verb == "DROP") {
		return problem(403, "agent_no_schema", "SQL: this space's organisation lets agents change rows but not create, alter or drop tables or indexes. A person can make the change.")
	}
	return nil
}

// databaseFull is the refusal when a change would take a database past its
// cap.
func databaseFull(limit int64) *Error {
	return problem(507, "storage_limit", fmt.Sprintf("SQL: the database is full (%s); the change was undone.", byteSize(limit)))
}

func byteSize(n int64) string {
	if n >= 1<<30 && n%(1<<30) == 0 {
		return fmt.Sprintf("%d GB", n>>30)
	}
	return fmt.Sprintf("%d MB", n>>20)
}
