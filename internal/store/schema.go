package store

// migrations are applied in order; PRAGMA user_version records how many have run.
// Never edit or reorder an existing entry: append a new one at the end. Branches that add
// migrations at the same time get the same number, so the leader decides the order they
// are merged in.
//
// There are none yet: the tables come with the features that need them, after their design
// (openspec/changes/) is approved.
var migrations = []string{}
