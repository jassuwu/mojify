package score

import "math"

// Powers by table: four digits right, ten times quicker than math.Pow.
var (
	logTable = func() (t [4097]float32) {
		for i := range t {
			t[i] = float32(math.Log2(1 + float64(i)/4096))
		}
		return t
	}()
	expTable = func() (t [4097]float32) {
		for i := range t {
			t[i] = float32(math.Exp2(float64(i) / 4096))
		}
		return t
	}()
)

// power is x^p for x >= 0.
func power(x, p float32) float32 {
	if x <= 1e-30 {
		if p == 0 {
			return 1
		}
		return 0
	}
	bits := math.Float32bits(x)
	m := bits & 0x7FFFFF
	l := float32(int(bits>>23)-127) + logTable[m>>11] + (logTable[m>>11+1]-logTable[m>>11])*float32(m&0x7FF)/2048
	l *= p
	whole := math.Floor(float64(l))
	if whole < -126 {
		return 0
	}
	f := (l - float32(whole)) * 4096
	i := int(f)
	e := expTable[i] + (expTable[i+1]-expTable[i])*(f-float32(i))
	return e * math.Float32frombits(uint32(int(whole)+127)<<23)
}
