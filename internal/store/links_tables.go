package store

// linkTables are the links' tables in tables: here, as they are named only in the links'
// files (ADR 0012).
var linkTables = []tableEntry{
	{name: "item_links", owner: ownerGitHub, reset: resetKeeps, why: "the links the user made are not in Asana"},
}
