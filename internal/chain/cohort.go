package chain

// Count cohorts are cumulative: addresses holding at least the threshold.
const (
	CountCohorts  = 8
	SupplyCohorts = 10
)

// CountNames keeps the metric names of the original API.
var CountNames = [CountCohorts]string{
	"nonezero", "centi", "deci", "one", "deca", "hecto", "kilo", "ten_kilo",
}

// SupplyNames are the balance bands, each named by its lower edge.
var SupplyNames = [SupplyCohorts]string{
	"little_balance", "milli_balance", "centi_balance", "deci_balance", "one_balance",
	"deca_balance", "hecto_balance", "kilo_balance", "ten_kilo_balance", "hundred_kilo_balance",
}

var countFloor = [CountCohorts]Sats{1, 1e6, 1e7, 1e8, 1e9, 1e10, 1e11, 1e12}

var supplyFloor = [SupplyCohorts]Sats{0, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10, 1e11, 1e12, 1e13}

// Cohorts is the address distribution at one block.
type Cohorts struct {
	Counts [CountCohorts]int64 `json:"counts"`
	Supply [SupplyCohorts]Sats `json:"supply"`
}

// Move records one address going from an old balance to a new one.
func (c *Cohorts) Move(from, to Sats) {
	c.apply(from, -1)
	c.apply(to, 1)
}

func (c *Cohorts) apply(balance Sats, sign int64) {
	if balance <= 0 {
		return
	}
	for i, floor := range countFloor {
		if balance >= floor {
			c.Counts[i] += sign
		}
	}
	c.Supply[supplyBand(balance)] += Sats(sign) * balance
}

func supplyBand(balance Sats) int {
	for i := SupplyCohorts - 1; i > 0; i-- {
		if balance >= supplyFloor[i] {
			return i
		}
	}
	return 0
}
