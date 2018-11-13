// Package oldhcl decodes HCL into usable Go structures.
//
// DEPRECATED (ACL-Legacy-Compat)
//
// Unfortunately in 2016 Consul vendored HCL in a 10-day window where strings
// were allowed to be multiline without heredocs. This was disallowed shortly
// after introduction.
//
// Even more unfortunately we used this syntax explicitly in our "how to use
// Sentinel with Consul" guide on the website.
//
// After updating to the latest version of HCL (v1) existing Sentinel policies
// using multiline strings do not validate and it manifests as a runtime 403
// access denied in lots of places which isn't great.
//
// To support this change we needed to vendor the old permissive HCL scanner to
// convert multline STRING tokens into HEREDOC tokens as best we can, and then
// pass that output back through the real HCL parser. It's gross, but it's the
// least-gross option.
//
// Luckily it only matters for Sentinel AFAICT so we can keep this insanity out
// of OSS.
//
// See ../oldhcl-regenerate.sh for details on what is different with this fork.
package oldhcl
