package encodify

import "errors"

// Recovery: a version-2 frame is followed by Reed-Solomon parity, about 5 % of the frame, so a
// text that lost a few words or letters on the way (a typo, an autocorrected word, a letter a
// keyboard wrote differently) still decodes.
//
//	frame | parity(block 0) | parity(block 1) | ...
//
// The frame is split into blocks of at most recoveryBlockData bytes, interleaved (byte i goes to
// block i % blocks), so damage in one place is spread over the blocks. A block of d bytes gets
// 2*ceil(d/40) parity bytes: it corrects one wrong byte, or two bytes known to be missing, per
// 40 bytes. The parity length follows from the frame length alone, so nothing marks it.
const recoveryBlockData = 230

var errTooDamaged = errors.New("encodify: too damaged to recover")

func recoveryBlocks(k int) int { return (k + recoveryBlockData - 1) / recoveryBlockData }

func parityLen(d int) int { return 2 * ((d + 39) / 40) }

// recoveryLen is the parity length of a k-byte frame.
func recoveryLen(k int) int {
	nb := recoveryBlocks(k)
	n := 0
	for j := 0; j < nb; j++ {
		n += parityLen(blockLen(k, nb, j))
	}
	return n
}

func blockLen(k, nb, j int) int {
	if j < k%nb {
		return k/nb + 1
	}
	return k / nb
}

// addRecovery returns the frame followed by its parity.
func addRecovery(frame []byte) []byte {
	k := len(frame)
	nb := recoveryBlocks(k)
	out := make([]byte, 0, k+recoveryLen(k))
	out = append(out, frame...)
	for j := 0; j < nb; j++ {
		data := make([]byte, 0, blockLen(k, nb, j))
		for i := j; i < k; i += nb {
			data = append(data, frame[i])
		}
		out = append(out, rsEncode(data, parityLen(len(data)))...)
	}
	return out
}

// recoverFrame corrects wire (a frame and its parity) and returns the frame. erased lists the
// positions in wire known to be unreadable.
func recoverFrame(wire []byte, erased []int) ([]byte, bool) {
	n := len(wire)
	k := -1
	for c := n - 2; c >= minFrameLen && 2*c >= n; c-- { // c + recoveryLen(c) grows with c: one c at most fits
		if c+recoveryLen(c) == n {
			k = c
			break
		}
	}
	if k < 0 {
		return nil, false
	}
	isErased := make(map[int]bool, len(erased))
	for _, e := range erased {
		isErased[e] = true
	}
	nb := recoveryBlocks(k)
	frame := make([]byte, k)
	off := k
	for j := 0; j < nb; j++ {
		d := blockLen(k, nb, j)
		p := parityLen(d)
		block := make([]byte, 0, d+p)
		var pos []int
		for i := j; i < k; i += nb {
			if isErased[i] {
				pos = append(pos, len(block))
			}
			block = append(block, wire[i])
		}
		for i := off; i < off+p; i++ {
			if isErased[i] {
				pos = append(pos, len(block))
			}
			block = append(block, wire[i])
		}
		off += p
		fixed, err := rsCorrect(block, p, pos)
		if err != nil {
			return nil, false
		}
		for t, i := 0, j; i < k; t, i = t+1, i+nb {
			frame[i] = fixed[t]
		}
	}
	return frame, true
}

// ---- Reed-Solomon over GF(256), polynomial 0x11d, generator 2, first root 1 ----
//
// Polynomials are byte slices, highest degree first.

var (
	gfExp [512]byte
	gfLog [256]int
)

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		gfExp[i] = byte(x)
		gfLog[x] = i
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11d
		}
	}
	for i := 255; i < 512; i++ {
		gfExp[i] = gfExp[i-255]
	}
}

func gfMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[gfLog[a]+gfLog[b]]
}

func gfDiv(a, b byte) byte {
	if a == 0 {
		return 0
	}
	return gfExp[(gfLog[a]+255-gfLog[b])%255]
}

// gfPow2 is 2^n, n may be negative.
func gfPow2(n int) byte { return gfExp[((n%255)+255)%255] }

func gfInv(x byte) byte { return gfExp[255-gfLog[x]] }

func polyScale(p []byte, x byte) []byte {
	r := make([]byte, len(p))
	for i, c := range p {
		r[i] = gfMul(c, x)
	}
	return r
}

func polyAdd(p, q []byte) []byte {
	r := make([]byte, max(len(p), len(q)))
	copy(r[len(r)-len(p):], p)
	for i, c := range q {
		r[i+len(r)-len(q)] ^= c
	}
	return r
}

func polyMul(p, q []byte) []byte {
	r := make([]byte, len(p)+len(q)-1)
	for j, b := range q {
		for i, a := range p {
			r[i+j] ^= gfMul(a, b)
		}
	}
	return r
}

func polyEval(p []byte, x byte) byte {
	y := p[0]
	for _, c := range p[1:] {
		y = gfMul(y, x) ^ c
	}
	return y
}

// polyRem is the remainder of dividend / divisor, for a monic divisor.
func polyRem(dividend, divisor []byte) []byte {
	out := append([]byte(nil), dividend...)
	for i := 0; i <= len(dividend)-len(divisor); i++ {
		if c := out[i]; c != 0 {
			for j := 1; j < len(divisor); j++ {
				out[i+j] ^= gfMul(divisor[j], c)
			}
		}
	}
	return out[len(out)-(len(divisor)-1):]
}

func rsEncode(msg []byte, nsym int) []byte {
	gen := []byte{1}
	for i := 0; i < nsym; i++ {
		gen = polyMul(gen, []byte{1, gfPow2(i)})
	}
	buf := make([]byte, len(msg)+nsym)
	copy(buf, msg)
	for i := range msg {
		if c := buf[i]; c != 0 {
			for j := 1; j < len(gen); j++ {
				buf[i+j] ^= gfMul(gen[j], c)
			}
		}
	}
	return buf[len(msg):]
}

// rsCorrect corrects msg (data and nsym parity bytes, at most 255 in all) and returns the data.
// erase holds positions known to be wrong; it corrects e errors and f erasures when 2e+f <= nsym.
func rsCorrect(msg []byte, nsym int, erase []int) ([]byte, error) {
	if len(msg) > 255 || len(erase) > nsym {
		return nil, errTooDamaged
	}
	out := append([]byte(nil), msg...)
	for _, e := range erase {
		out[e] = 0
	}
	synd := rsSyndromes(out, nsym)
	if allZero(synd) {
		return out[:len(out)-nsym], nil
	}
	fsynd := forneySyndromes(synd, erase, len(out))
	errLoc, err := errorLocator(fsynd, nsym, len(erase))
	if err != nil {
		return nil, err
	}
	reversed := make([]byte, len(errLoc))
	for i, c := range errLoc {
		reversed[len(errLoc)-1-i] = c
	}
	errPos, err := findErrors(reversed, len(out))
	if err != nil {
		return nil, err
	}
	out, err = correctErrata(out, synd, append(append([]int(nil), erase...), errPos...))
	if err != nil {
		return nil, err
	}
	if !allZero(rsSyndromes(out, nsym)) {
		return nil, errTooDamaged
	}
	return out[:len(out)-nsym], nil
}

// rsSyndromes returns the syndromes with a leading 0, as the algorithms below index them.
func rsSyndromes(msg []byte, nsym int) []byte {
	s := make([]byte, nsym+1)
	for i := 0; i < nsym; i++ {
		s[i+1] = polyEval(msg, gfPow2(i))
	}
	return s
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

func forneySyndromes(synd []byte, erase []int, n int) []byte {
	f := append([]byte(nil), synd[1:]...)
	for _, p := range erase {
		x := gfPow2(n - 1 - p)
		for j := 0; j < len(f)-1; j++ {
			f[j] = gfMul(f[j], x) ^ f[j+1]
		}
	}
	return f
}

// errorLocator runs Berlekamp-Massey on the Forney syndromes.
func errorLocator(synd []byte, nsym, eraseCount int) ([]byte, error) {
	errLoc, oldLoc := []byte{1}, []byte{1}
	shift := len(synd) - nsym
	for i := 0; i < nsym-eraseCount; i++ {
		k := i + shift
		delta := synd[k]
		for j := 1; j < len(errLoc); j++ {
			delta ^= gfMul(errLoc[len(errLoc)-1-j], synd[k-j])
		}
		oldLoc = append(oldLoc, 0)
		if delta != 0 {
			if len(oldLoc) > len(errLoc) {
				newLoc := polyScale(oldLoc, delta)
				oldLoc = polyScale(errLoc, gfInv(delta))
				errLoc = newLoc
			}
			errLoc = polyAdd(errLoc, polyScale(oldLoc, delta))
		}
	}
	for len(errLoc) > 0 && errLoc[0] == 0 {
		errLoc = errLoc[1:]
	}
	if errs := len(errLoc) - 1; errs*2+eraseCount > nsym {
		return nil, errTooDamaged
	}
	return errLoc, nil
}

// findErrors is a Chien search: the positions whose locator root it finds.
func findErrors(errLoc []byte, n int) ([]int, error) {
	errs := len(errLoc) - 1
	var pos []int
	for i := 0; i < n; i++ {
		if polyEval(errLoc, gfPow2(i)) == 0 {
			pos = append(pos, n-1-i)
		}
	}
	if len(pos) != errs {
		return nil, errTooDamaged
	}
	return pos, nil
}

// correctErrata applies Forney's algorithm to the errors and erasures at pos.
func correctErrata(msg, synd []byte, pos []int) ([]byte, error) {
	coefPos := make([]int, len(pos))
	errLoc := []byte{1}
	for i, p := range pos {
		coefPos[i] = len(msg) - 1 - p
		errLoc = polyMul(errLoc, polyAdd([]byte{1}, []byte{gfPow2(coefPos[i]), 0}))
	}
	rs := make([]byte, len(synd))
	for i, c := range synd {
		rs[len(synd)-1-i] = c
	}
	divisor := make([]byte, len(errLoc)+1)
	divisor[0] = 1
	eval := polyRem(polyMul(rs, errLoc), divisor) // remainder, highest degree first
	x := make([]byte, len(coefPos))
	for i, c := range coefPos {
		x[i] = gfPow2(-(255 - c))
	}
	out := append([]byte(nil), msg...)
	for i, xi := range x {
		xiInv := gfInv(xi)
		prime := byte(1)
		for j, xj := range x {
			if j != i {
				prime = gfMul(prime, 1^gfMul(xiInv, xj))
			}
		}
		if prime == 0 {
			return nil, errTooDamaged
		}
		y := gfMul(xi, polyEval(eval, xiInv))
		out[pos[i]] ^= gfDiv(y, prime)
	}
	return out, nil
}
