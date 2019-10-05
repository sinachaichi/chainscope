package chain

const (
	halvingInterval = 210000
	initialSubsidy  = Sats(50 * satsPerBTC)
)

// Subsidy is the new coins created by the block at height.
func Subsidy(height int) Sats {
	era := uint(height / halvingInterval)
	if height < 0 || era >= 64 {
		return 0
	}
	return initialSubsidy >> era
}

// Supply is the total issued after the block at height, genesis included.
func Supply(height int) Sats {
	var total Sats
	left := height + 1
	for h := 0; left > 0; h += halvingInterval {
		s := Subsidy(h)
		if s == 0 {
			break
		}
		n := left
		if n > halvingInterval {
			n = halvingInterval
		}
		total += Sats(n) * s
		left -= n
	}
	return total
}
