// package filter provides a filter for the upgrade test generator. It is used to filter out
// test cases that are not relevant to the upgrade test generator.
package filter

// Slice filters the given slice to only those that match the criteria with the matcher function given.
// TODO: implement filtering
// TODO: change API to support passing in a matcher function instead of string args
func Slice[T any](in []T, matches func(T) bool) []T {
	var out []T
	for _, e := range in {
		if matches(e) {
			out = append(out, e)
		}
	}
	return out
}
