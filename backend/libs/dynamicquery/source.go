package dynamicquery

// Source is where the fields of one subject read from: its own table for
// conditions, the tables that suggest values, and the table of its
// user-defined attributes.
type Source struct {
	// Columns says how the fields read on the subject's own table. A query
	// against a rollup or another table binds with that table's Columns.
	Columns *Columns

	// ValueSources says where the fixed fields' value suggestions are read
	// from. The first source that has a field answers it.
	ValueSources []ValueSource

	// CustomKeySource says where the user-defined attributes are read from.
	// Every listing, lookup, value read and condition binding of a custom
	// field goes through it, so the fields a source lists are the fields it
	// can bind. Nil for a subject whose fields are all fixed.
	CustomKeySource *CustomKeySource
}
