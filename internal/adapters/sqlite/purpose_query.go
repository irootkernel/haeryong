package sqlite

import "haeryong.local/haeryong/internal/domain"

// Metadata discovery requires the same exact-version read authority as Versions.
// A project-only summary must not classify an unreadable published version.
const visibleVersionJoin = `LEFT JOIN document_versions pv ON pv.version_id=(
 SELECT v.version_id FROM document_versions v WHERE v.document_id=d.document_id AND v.sequence>0
 AND (? OR (? AND d.project_id IN (SELECT value FROM json_each(?)) AND v.version_id IN (SELECT value FROM json_each(?))))
 ORDER BY v.sequence DESC LIMIT 1)`
const documentPurposePredicate = `(?='' OR (pv.version_id IS NOT NULL AND ((?='unclassified' AND pv.document_purpose IS NULL) OR pv.document_purpose=?)))`

const contextRefPredicate = `(?='' OR EXISTS(SELECT 1 FROM json_each(pv.context_refs) WHERE value=? COLLATE BINARY))`

func firstContextRef(filter []string) string {
	if len(filter) == 0 {
		return ""
	}
	return filter[0]
}

func visibleVersionArgs(scope domain.CredentialScope) []any {
	owner, _, projects, versions := scopeValues(scope)
	return []any{owner, admits("version.read", scope.Actions...), projects, versions}
}

func (t *writeTx) QueryDocumentMetadata(scope domain.CredentialScope, document string) (domain.Version, error) {
	var v domain.Version
	args := append(visibleVersionArgs(scope), document)
	err := t.tx.QueryRowContext(t.ctx, `SELECT pv.version_id,coalesce(pv.document_purpose,''),coalesce(pv.project_name_snapshot,''),pv.context_refs
 FROM documents d `+visibleVersionJoin+` WHERE d.document_id=? AND d.lifecycle NOT IN ('trash','purged') AND pv.version_id IS NOT NULL`, args...).Scan(&v.ID, &v.DocumentPurpose, &v.ProjectNameSnapshot, &v.ContextRefs)
	return v, notFound(err)
}
