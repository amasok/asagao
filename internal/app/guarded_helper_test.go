package app

// Guarded is r asking required whether a confirm token is required, whatever UseCases it
// came from (the tests').
func (r *Relations) Guarded(required func() (bool, error)) *Relations {
	g := *r
	g.required = required
	return &g
}

// Guarded is Relations.Guarded for the comments.
func (c *Comments) Guarded(required func() (bool, error)) *Comments {
	g := *c
	g.required = required
	return &g
}
