//go:build race

package policy

// raceEnabled is true under the race detector, which slows the generated
// tests about tenfold; they run a tenth of their cases there.
const raceEnabled = true
