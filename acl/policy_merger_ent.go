// +build consulent

package acl

type enterprisePolicyRulesMergeContext struct {
	Namespaces        map[string]*policyRulesMergeContext
	NamespacePrefixes map[string]*policyRulesMergeContext
}

func (ctx *enterprisePolicyRulesMergeContext) init() {
	ctx.Namespaces = make(map[string]*policyRulesMergeContext)
	ctx.NamespacePrefixes = make(map[string]*policyRulesMergeContext)
}

func (ctx *enterprisePolicyRulesMergeContext) merge(policy *EnterprisePolicyRules) {
	for _, rule := range policy.Namespaces {
		policyRules, ok := ctx.Namespaces[rule.Namespace]
		if ok {
			policyRules.merge(&rule.PolicyRules)
		} else {
			// make a new policy rules context
			prCtx := &policyRulesMergeContext{}
			prCtx.init()
			// merge all policy rules
			prCtx.merge(&rule.PolicyRules)
			ctx.Namespaces[rule.Namespace] = prCtx
		}
	}

	for _, rule := range policy.NamespacePrefixes {
		policyRules, ok := ctx.NamespacePrefixes[rule.Namespace]
		if ok {
			policyRules.merge(&rule.PolicyRules)
		} else {
			// make a new policy rules context
			prCtx := &policyRulesMergeContext{}
			prCtx.init()
			// merge all policy rules
			prCtx.merge(&rule.PolicyRules)
			ctx.NamespacePrefixes[rule.Namespace] = prCtx
		}
	}
}

func (ctx *enterprisePolicyRulesMergeContext) update(merged *EnterprisePolicyRules) {
	for ns, rules := range ctx.Namespaces {
		nsRule := &NamespaceRule{
			Namespace: ns,
		}

		rules.update(&nsRule.PolicyRules)
		merged.Namespaces = append(merged.Namespaces, nsRule)
	}

	for ns, rules := range ctx.NamespacePrefixes {
		nsRule := &NamespaceRule{
			Namespace: ns,
		}

		rules.update(&nsRule.PolicyRules)
		merged.NamespacePrefixes = append(merged.NamespacePrefixes, nsRule)
	}
}
