package rpc

// Anonymous install statistics. Local UI only.
const (
	MethodStatsGet = "stats.get"
	MethodStatsSet = "stats.set"
)

// Stats is the owner's choice. Available is false in builds from source,
// which send nothing; Asked is false until the owner chose.
type Stats struct {
	Available bool `json:"available"`
	Asked     bool `json:"asked"`
	Enabled   bool `json:"enabled"`
}

// StatsSetParams saves the choice.
type StatsSetParams struct {
	Enabled bool `json:"enabled"`
}
