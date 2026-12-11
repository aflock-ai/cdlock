package release.tagatcommit

# #12607: a release's source-git evidence must show a release tag at the
# commit it attests. The functionary pins WHICH workflow ran and from which
# ref; this pins WHAT it released. A run of release-fanout.yml dispatched on
# refs/heads/main with no tag on the checked-out commit matches the main
# functionary, and without this rule it would produce passing release
# evidence for an untagged commit.
#
# The git attestor records only tags that point at HEAD: annotated tags under
# `tags` (TagObjects whose target is HEAD) and lightweight ones under `refs`
# (refs whose hash is HEAD). Either counts. Every published release from
# v3.0.6 to v4.7.0-rc.2 records its annotated tag under `tags`.
#
# Deliberately NOT required: commithashverified (absent before v4.x evidence)
# and a clean status (every published release records one modified path).
# Requiring either would refuse releases already out.
#
# Reachability from main is not decidable here: rego sees one attestation and
# the attestor records no ancestry. It is carried by the functionary (a
# workflow_dispatch run at refs/heads/main checks out a tag on main's tip) and
# by release-fanout.yml's own guard.

release_tag(name) {
	is_string(name)
	regex.match(`^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.?[0-9]+)?$`, name)
}

tags_at_head[name] {
	t := input.tags[_]
	is_object(t)
	name := t.name
	release_tag(name)
}

tags_at_head[name] {
	r := input.refs[_]
	is_string(r)
	startswith(r, "refs/tags/")
	name := substring(r, count("refs/tags/"), -1)
	release_tag(name)
}

deny[msg] {
	not is_string(object.get(input, "commithash", null))
	msg := "unreadable evidence: git commit hash is missing or is not a string"
}

deny[msg] {
	c := object.get(input, "commithash", null)
	is_string(c)
	not regex.match(`^[0-9a-f]{40}$`, c)
	msg := "git attestor did not record an exact lowercase commit hash"
}

deny[msg] {
	tags := object.get(input, "tags", [])
	not is_array(tags)
	msg := "unreadable evidence: git tags is not an array"
}

deny[msg] {
	refs := object.get(input, "refs", [])
	not is_array(refs)
	msg := "unreadable evidence: git refs is not an array"
}

deny[msg] {
	count(tags_at_head) == 0
	msg := sprintf("no release tag (v<major>.<minor>.<patch>[-rc.N]) points at the attested commit %v; release evidence must come from a tagged commit", [object.get(input, "commithash", "")])
}
