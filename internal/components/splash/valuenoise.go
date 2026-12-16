package splash

import "math"

// glowNoise samples a fixed texture in sphere coordinates, without a longitude seam.
type glowNoise struct {
	seed int
}

func newGlowNoise(seed int) glowNoise {
	if seed == 0 {
		seed = 1337
	}
	return glowNoise{seed: seed}
}

func (g glowNoise) sample(x, y, z float64) float64 {
	broad := valueNoise3D(x*2, y*3, z*2, g.seed)
	fine := valueNoise3D(x*4, y*6, z*4, g.seed+17)
	return 0.55 + 0.3*broad + 0.15*fine
}

func valueNoise3D(x, y, z float64, seed int) float64 {
	z0 := math.Floor(z)
	fz := z - z0
	uz := fz * fz * (3 - 2*fz)
	front := valueNoise2D(x, y, seed+int(z0))
	back := valueNoise2D(x, y, seed+int(z0)+1)
	return front*(1-uz) + back*uz
}

func valueNoise2D(x, y float64, seed int) float64 {
	x0 := math.Floor(x)
	y0 := math.Floor(y)
	fx := x - x0
	fy := y - y0
	// Smoothstep
	ux := fx * fx * (3 - 2*fx)
	uy := fy * fy * (3 - 2*fy)

	n00 := hash2(int(x0), int(y0), seed)
	n10 := hash2(int(x0)+1, int(y0), seed)
	n01 := hash2(int(x0), int(y0)+1, seed)
	n11 := hash2(int(x0)+1, int(y0)+1, seed)

	nx0 := n00*(1-ux) + n10*ux
	nx1 := n01*(1-ux) + n11*ux
	return nx0*(1-uy) + nx1*uy
}

func hash2(x, y, seed int) float64 {
	n := x*374761393 + y*668265263 + seed*1442695041
	n = (n ^ (n >> 13)) * 1274126177
	n ^= (n >> 16)
	return float64(n&0xffff)/32767.5 - 1 // [-1, 1]
}
