package traverse

// Routes returns how many addresses the client remembers a way to.
func (c *Client) Routes() int { return len(c.routes) }
