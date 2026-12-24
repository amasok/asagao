package store

// gitHubTables are GitHub's tables in tables: here, as they are named only in GitHub's
// files (ADR 0012).
var gitHubTables = []tableEntry{
	{name: "gh_state", owner: ownerGitHub, reset: resetKeeps, why: gitHubStays},
	{name: "gh_pulls", owner: ownerGitHub, reset: resetKeeps, why: gitHubStays},
	{name: "gh_projects", owner: ownerGitHub, reset: resetKeeps, why: gitHubStays},
	{name: "gh_project_items", owner: ownerGitHub, reset: resetKeeps, why: gitHubStays},
}

const gitHubStays = "another account's, GitHub's: its logout empties it"
