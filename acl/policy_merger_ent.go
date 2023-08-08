//go:build consulent
// +build consulent

package acl

type enterprisePolicyRulesMergeContext struct {
	Namespaces        map[string]*policyRulesMergeContext
	NamespacePrefixes map[string]*policyRulesMergeContext
	Partitions        map[string]*partitionRulesMergeContext
	PartitionPrefixes map[string]*partitionRulesMergeContext
}

type partitionRulesMergeContext struct {
	Rules             *policyRulesMergeContext
	Namespaces        map[string]*policyRulesMergeContext
	NamespacePrefixes map[string]*policyRulesMergeContext
}

func (ctx *enterprisePolicyRulesMergeContext) init() {
	ctx.Namespaces = make(map[string]*policyRulesMergeContext)
	ctx.NamespacePrefixes = make(map[string]*policyRulesMergeContext)
	ctx.Partitions = make(map[string]*partitionRulesMergeContext)
	ctx.PartitionPrefixes = make(map[string]*partitionRulesMergeContext)
}

func (ctx *enterprisePolicyRulesMergeContext) merge(policy *EnterprisePolicyRules) {
	// Merge the namespace and namespace prefix rules
	for _, rule := range policy.Namespaces {
		policyRules, ok := ctx.Namespaces[rule.Namespace]
		if ok {
			policyRules.merge(&rule.PolicyRules)
			mergeNamespaceAccess(policyRules, rule)
		} else {
			// make a new policy rules context
			prCtx := &policyRulesMergeContext{namespaceRule: rule.Access}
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
			mergeNamespaceAccess(policyRules, rule)
		} else {
			// make a new policy rules context
			prCtx := &policyRulesMergeContext{namespaceRule: rule.Access}
			prCtx.init()
			// merge all policy rules
			prCtx.merge(&rule.PolicyRules)
			ctx.NamespacePrefixes[rule.Namespace] = prCtx
		}
	}

	// Merge the partition and partition prefix rules as well as the namespace rules within them.
	for _, rule := range policy.Partitions {
		policyRules, ok := ctx.Partitions[rule.Partition]
		if ok {
			policyRules.Rules.merge(&rule.PolicyRules)
		} else {
			// make a new policy rules context
			prCtx := &policyRulesMergeContext{}
			prCtx.init()
			// merge all policy rules
			prCtx.merge(&rule.PolicyRules)
			ctx.Partitions[rule.Partition] = &partitionRulesMergeContext{
				Rules:             prCtx,
				Namespaces:        make(map[string]*policyRulesMergeContext),
				NamespacePrefixes: make(map[string]*policyRulesMergeContext),
			}
		}

		for _, nsRule := range rule.Namespaces {
			policyRules, ok := ctx.Partitions[rule.Partition].Namespaces[nsRule.Namespace]
			if ok {
				policyRules.merge(&nsRule.PolicyRules)
				mergeNamespaceAccess(policyRules, nsRule)
			} else {
				// make a new policy rules context
				prCtx := &policyRulesMergeContext{namespaceRule: nsRule.Access}
				prCtx.init()
				// merge all policy rules
				prCtx.merge(&nsRule.PolicyRules)
				ctx.Partitions[rule.Partition].Namespaces[nsRule.Namespace] = prCtx
			}
		}

		for _, nsRule := range rule.NamespacePrefixes {
			policyRules, ok := ctx.Partitions[rule.Partition].NamespacePrefixes[nsRule.Namespace]
			if ok {
				policyRules.merge(&nsRule.PolicyRules)
				mergeNamespaceAccess(policyRules, nsRule)
			} else {
				// make a new policy rules context
				prCtx := &policyRulesMergeContext{namespaceRule: nsRule.Access}
				prCtx.init()
				// merge all policy rules
				prCtx.merge(&nsRule.PolicyRules)
				ctx.Partitions[rule.Partition].NamespacePrefixes[nsRule.Namespace] = prCtx
			}
		}
	}

	for _, rule := range policy.PartitionPrefixes {
		policyRules, ok := ctx.PartitionPrefixes[rule.Partition]
		if ok {
			policyRules.Rules.merge(&rule.PolicyRules)
		} else {
			// make a new policy rules context
			prCtx := &policyRulesMergeContext{}
			prCtx.init()
			// merge all policy rules
			prCtx.merge(&rule.PolicyRules)
			ctx.PartitionPrefixes[rule.Partition] = &partitionRulesMergeContext{
				Rules:             prCtx,
				Namespaces:        make(map[string]*policyRulesMergeContext),
				NamespacePrefixes: make(map[string]*policyRulesMergeContext),
			}
		}

		for _, nsRule := range rule.Namespaces {
			policyRules, ok := ctx.PartitionPrefixes[rule.Partition].Namespaces[nsRule.Namespace]
			if ok {
				policyRules.merge(&nsRule.PolicyRules)
				mergeNamespaceAccess(policyRules, nsRule)
			} else {
				// make a new policy rules context
				prCtx := &policyRulesMergeContext{namespaceRule: nsRule.Access}
				prCtx.init()
				// merge all policy rules
				prCtx.merge(&nsRule.PolicyRules)
				ctx.PartitionPrefixes[rule.Partition].Namespaces[nsRule.Namespace] = prCtx
			}
		}

		for _, nsRule := range rule.NamespacePrefixes {
			policyRules, ok := ctx.PartitionPrefixes[rule.Partition].NamespacePrefixes[nsRule.Namespace]
			if ok {
				policyRules.merge(&nsRule.PolicyRules)
				mergeNamespaceAccess(policyRules, nsRule)
			} else {
				// make a new policy rules context
				prCtx := &policyRulesMergeContext{namespaceRule: nsRule.Access}
				prCtx.init()
				// merge all policy rules
				prCtx.merge(&nsRule.PolicyRules)
				ctx.PartitionPrefixes[rule.Partition].NamespacePrefixes[nsRule.Namespace] = prCtx
			}
		}
	}
}

func mergeNamespaceAccess(target *policyRulesMergeContext, next *NamespaceRule) {
	if takesPrecedenceOver(next.Access, target.namespaceRule) {
		target.namespaceRule = next.Access
	}
}

func (ctx *enterprisePolicyRulesMergeContext) fill(merged *EnterprisePolicyRules) {
	for ns, rules := range ctx.Namespaces {
		nsRule := &NamespaceRule{
			Namespace: ns,
			Access:    rules.namespaceRule,
		}

		rules.fill(&nsRule.PolicyRules)
		merged.Namespaces = append(merged.Namespaces, nsRule)
	}

	for ns, rules := range ctx.NamespacePrefixes {
		nsRule := &NamespaceRule{
			Namespace: ns,
			Access:    rules.namespaceRule,
		}

		rules.fill(&nsRule.PolicyRules)
		merged.NamespacePrefixes = append(merged.NamespacePrefixes, nsRule)
	}

	// update the partition rules and the namespace rules within them
	for partition, partitionCtx := range ctx.Partitions {
		partitionRule := &PartitionRule{
			Partition: partition,
		}

		for ns, rules := range partitionCtx.Namespaces {
			nsRule := &NamespaceRule{
				Namespace: ns,
				Access:    rules.namespaceRule,
			}

			rules.fill(&nsRule.PolicyRules)
			partitionRule.Namespaces = append(partitionRule.Namespaces, nsRule)
		}

		for ns, rules := range partitionCtx.NamespacePrefixes {
			nsRule := &NamespaceRule{
				Namespace: ns,
				Access:    rules.namespaceRule,
			}

			rules.fill(&nsRule.PolicyRules)
			partitionRule.NamespacePrefixes = append(partitionRule.NamespacePrefixes, nsRule)
		}

		partitionCtx.Rules.fill(&partitionRule.PolicyRules)
		merged.Partitions = append(merged.Partitions, partitionRule)
	}

	for partition, partitionCtx := range ctx.PartitionPrefixes {
		partitionRule := &PartitionRule{
			Partition: partition,
		}

		for ns, rules := range partitionCtx.Namespaces {
			nsRule := &NamespaceRule{
				Namespace: ns,
				Access:    rules.namespaceRule,
			}

			rules.fill(&nsRule.PolicyRules)
			partitionRule.Namespaces = append(partitionRule.Namespaces, nsRule)
		}

		for ns, rules := range partitionCtx.NamespacePrefixes {
			nsRule := &NamespaceRule{
				Namespace: ns,
				Access:    rules.namespaceRule,
			}

			rules.fill(&nsRule.PolicyRules)
			partitionRule.NamespacePrefixes = append(partitionRule.NamespacePrefixes, nsRule)
		}

		partitionCtx.Rules.fill(&partitionRule.PolicyRules)
		merged.PartitionPrefixes = append(merged.PartitionPrefixes, partitionRule)
	}
}
