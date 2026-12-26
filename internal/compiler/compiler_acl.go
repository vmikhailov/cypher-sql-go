package compiler

import (
	"fmt"
	"strings"

	"github.com/vmikhailov/cypher-sql-go/internal/ast"
)

const (
	defaultACLTable      = "node_acl"
	defaultACLNodeIDCol  = "node_id"
	defaultACLSubjectCol = "subject_id"
	defaultACLEffectCol  = "effect"
	defaultACLAllowValue = "allow"
	defaultACLDenyValue  = "deny"
	aclParamPrefix       = "acl_subject_"
)

func (a *ACLConfig) resolvedTable() string {
	if a.Table != "" {
		return a.Table
	}
	return defaultACLTable
}

func (a *ACLConfig) resolvedNodeIDCol() string {
	if a.NodeIDCol != "" {
		return a.NodeIDCol
	}
	return defaultACLNodeIDCol
}

func (a *ACLConfig) resolvedSubjectCol() string {
	if a.SubjectCol != "" {
		return a.SubjectCol
	}
	return defaultACLSubjectCol
}

func (a *ACLConfig) resolvedEffectCol() string {
	if a.EffectCol != "" {
		return a.EffectCol
	}
	return defaultACLEffectCol
}

func (a *ACLConfig) resolvedAllowValue() string {
	if a.AllowValue != "" {
		return a.AllowValue
	}
	return defaultACLAllowValue
}

func (a *ACLConfig) resolvedDenyValue() string {
	if a.DenyValue != "" {
		return a.DenyValue
	}
	return defaultACLDenyValue
}

func (c *Compiler) registerParam(name string, val any) string {
	idx, exists := c.paramSlots[name]
	if !exists {
		c.paramIndex++
		idx = c.paramIndex
		c.paramSlots[name] = idx
		c.paramOrder = append(c.paramOrder, name)
	}
	c.params[name] = val
	return c.schema.Dialect.ParamPlaceholder(name, idx)
}

func (c *Compiler) aclSubjectPlaceholders() []string {
	acl := c.schema.ACL
	if acl == nil || len(acl.Subjects) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(acl.Subjects))
	placeholders := make([]string, 0, len(acl.Subjects))
	for _, subj := range acl.Subjects {
		if seen[subj] {
			continue
		}
		seen[subj] = true
		pName := fmt.Sprintf("%s%d", aclParamPrefix, len(placeholders))
		placeholders = append(placeholders, c.registerParam(pName, subj))
	}
	return placeholders
}

// aclNodePredicate returns a SQL boolean expression restricting nodeIDExpr to nodes
// allowed for the configured ACL subjects (with explicit deny taking precedence over allow).
// Returns "" when ACL is nil. Fails closed with "1 = 0" when ACL is non-nil and Subjects is empty.
func (c *Compiler) aclNodePredicate(nodeIDExpr string) string {
	acl := c.schema.ACL
	if acl == nil {
		return ""
	}
	placeholders := c.aclSubjectPlaceholders()
	if len(placeholders) == 0 {
		return "1 = 0"
	}

	tbl := acl.resolvedTable()
	nodeCol := acl.resolvedNodeIDCol()
	subjCol := acl.resolvedSubjectCol()
	effCol := acl.resolvedEffectCol()
	allowVal := SanitizeSQLLiteral(acl.resolvedAllowValue())
	denyVal := SanitizeSQLLiteral(acl.resolvedDenyValue())
	inList := strings.Join(placeholders, ", ")

	allowExists := fmt.Sprintf(
		"EXISTS (SELECT 1 FROM %s _acl_a WHERE _acl_a.%s = %s AND _acl_a.%s IN (%s) AND _acl_a.%s = '%s')",
		tbl, nodeCol, nodeIDExpr, subjCol, inList, effCol, allowVal,
	)
	denyNotExists := fmt.Sprintf(
		"NOT EXISTS (SELECT 1 FROM %s _acl_d WHERE _acl_d.%s = %s AND _acl_d.%s IN (%s) AND _acl_d.%s = '%s')",
		tbl, nodeCol, nodeIDExpr, subjCol, inList, effCol, denyVal,
	)
	return "(" + allowExists + " AND " + denyNotExists + ")"
}

// aclEdgePredicate returns a SQL boolean expression restricting edgeAlias so that
// both endpoints (from_id and to_id) are accessible under the configured ACL.
// Returns "" when ACL is nil. Fails closed with "1 = 0" when ACL is non-nil and Subjects is empty.
func (c *Compiler) aclEdgePredicate(edgeAlias string) string {
	acl := c.schema.ACL
	if acl == nil {
		return ""
	}
	if len(acl.Subjects) == 0 {
		return "1 = 0"
	}
	fromPred := c.aclNodePredicate(edgeAlias + "." + c.schema.EdgeFromCol)
	toPred := c.aclNodePredicate(edgeAlias + "." + c.schema.EdgeToCol)
	return "(" + fromPred + " AND " + toPred + ")"
}

func (c *Compiler) appendACLNodePredicate(nodeIDExpr string, conds *[]string) {
	if pred := c.aclNodePredicate(nodeIDExpr); pred != "" {
		*conds = append(*conds, pred)
	}
}

func (c *Compiler) appendACLEdgePredicate(edgeAlias string, conds *[]string) {
	if pred := c.aclEdgePredicate(edgeAlias); pred != "" {
		*conds = append(*conds, pred)
	}
}

func isReservedACLParam(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), aclParamPrefix)
}

func (c *Compiler) newSubCompiler(q *ast.Query) *Compiler {
	sub := NewCompilerWithOptions(q, c.initialParams, c.schema)
	sub.paramIndex = c.paramIndex
	sub.paramSlots = c.paramSlots
	sub.paramOrder = c.paramOrder
	return sub
}

func (c *Compiler) mergeSubCompilerParams(sub *Compiler, compiled *CompiledQuery) {
	c.paramIndex = sub.paramIndex
	c.paramOrder = sub.paramOrder
	for k, v := range compiled.Params {
		if isReservedACLParam(k) {
			if _, alreadySet := c.params[k]; alreadySet {
				continue
			}
		}
		c.params[k] = v
	}
}

func (c *Compiler) validateACL() error {
	acl := c.schema.ACL
	if acl == nil {
		return nil
	}
	if err := ValidateIdentifier("ACL table", acl.resolvedTable()); err != nil {
		return err
	}
	if err := ValidateIdentifier("ACL node ID column", acl.resolvedNodeIDCol()); err != nil {
		return err
	}
	if err := ValidateIdentifier("ACL subject column", acl.resolvedSubjectCol()); err != nil {
		return err
	}
	if err := ValidateIdentifier("ACL effect column", acl.resolvedEffectCol()); err != nil {
		return err
	}
	if strings.EqualFold(acl.resolvedAllowValue(), acl.resolvedDenyValue()) {
		return fmt.Errorf("invalid ACL config: AllowValue %q and DenyValue %q must be distinct",
			acl.resolvedAllowValue(), acl.resolvedDenyValue())
	}
	for k := range c.initialParams {
		if isReservedACLParam(k) {
			return fmt.Errorf("parameter %q uses reserved ACL prefix %q", k, aclParamPrefix)
		}
	}
	return nil
}
