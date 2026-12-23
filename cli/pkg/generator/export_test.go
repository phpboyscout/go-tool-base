package generator

var CalculateHash = calculateHash
var ResolveCommandFileConflict = (*Generator).resolveCommandFileConflict

func (g *Generator) RegisterSubcommand() error {
	_, err := g.registerSubcommand()

	return err
}

func (g *Generator) DeregisterSubcommand() error {
	plan, err := g.planDeregistration()
	if err != nil {
		return err
	}

	return g.deregisterSubcommand(plan)
}
