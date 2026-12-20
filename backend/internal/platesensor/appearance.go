package platesensor

import (
	"math"
	"time"
)

const (
	appearanceWidth       = 48
	appearanceHeight      = 28
	appearanceMaxGap      = 140 * time.Second
	overlapHistoryLimit   = 64
	appearanceSampleLimit = 6
)

// plateAppearance samples the surrounding vehicle from the NV12 luma plane.
func plateAppearance(frame []byte, box [4]int) []byte {
	if box[2] < 35 {
		return nil
	}
	return sampleVehicleView(frame, box)
}

func sampleVehicleView(frame []byte, box [4]int) []byte {
	x, y, w, h := box[0], box[1], box[2], box[3]
	if len(frame) < FrameWidth*FrameHeight || w < 24 || h < 12 || x < 0 || y < 0 || x+w > FrameWidth || y+h > FrameHeight {
		return nil
	}
	left, right := max(0, x-(55*w+50)/100), min(FrameWidth, x+(155*w+50)/100)
	top, bottom := max(0, y-(140*h+50)/100), min(FrameHeight, y+(140*h+50)/100)
	var columns [appearanceWidth * 2]int
	for i := range columns {
		columns[i] = left + (2*i+1)*(right-left)/(4*appearanceWidth)
	}
	pixels := make([]byte, appearanceWidth*appearanceHeight)
	for row := range appearanceHeight {
		a := (top + (4*row+1)*(bottom-top)/(4*appearanceHeight)) * FrameWidth
		b := (top + (4*row+3)*(bottom-top)/(4*appearanceHeight)) * FrameWidth
		for col := range appearanceWidth {
			c, d := columns[col*2], columns[col*2+1]
			pixels[row*appearanceWidth+col] = byte((int(frame[a+c]) + int(frame[a+d]) + int(frame[b+c]) + int(frame[b+d]) + 2) / 4)
		}
	}
	return pixels
}

func canCompareSmallViews(a, b [4]int) bool {
	w, h := max(a[2], b[2]), max(a[3], b[3])
	if min(a[2], b[2]) < 24 || w > 42 || min(a[3], b[3]) < 12 || 3*min(a[2], b[2]) < 2*w {
		return false
	}
	x, y := center(a)
	bx, by := center(b)
	return math.Abs(x-bx) <= .48*float64(w) && math.Abs(y-by) <= .90*float64(h)
}

// Keep a small view only where a published plate could switch to a new track.
func needsContinuityView(tracks []*plateTrack, assigned int, at time.Time, box [4]int) bool {
	if box[2] < 24 || box[2] > 42 || box[3] < 12 {
		return false
	}
	for i, track := range tracks {
		if track.sent == 0 || track.support < 3 || track.ambiguous || !track.hasVerification || len(track.best.reading.Number) < 3 {
			continue
		}
		age := at.Sub(track.last)
		if i == assigned || age >= 0 && age <= 250*time.Millisecond && canCompareSmallViews(track.box, box) {
			return true
		}
	}
	return false
}

func trackRetention(t *plateTrack) time.Duration {
	if t.best.reading.Confidence < .70 {
		return trackRecentGap
	}
	if t.establishedFollowing() {
		if t.hasLongFollowingEvidence() {
			return longFollowingGap
		}
		return followingMaxGap
	}
	if len(t.best.appearance) == appearanceWidth*appearanceHeight && len(t.best.reading.Number) >= 3 && t.hasVerification && t.numberVerified() {
		return appearanceMaxGap
	}
	return trackRecentGap
}

func (t *plateTrack) stronglyVerifiedContinuation() bool {
	reading := t.best.reading
	return len(reading.Number) == 4 && reading.Confidence >= .70 && t.support >= 10 &&
		t.hasVerification && t.votes[reading.Number].wideVerification >= .95 && t.numberVerified()
}

func (t *plateTrack) canRemainRecent() bool {
	return !t.ambiguous && t.support > 0 &&
		(t.best.reading.Confidence >= .82 || t.support >= 3 && trackRetention(t) > trackRecentGap &&
			(t.best.reading.Confidence >= .77 || t.stronglyVerifiedContinuation()))
}

func (t *plateTrack) rememberAppearance(o observation, p EnginePlate) {
	verification := p.NumberScores[o.reading.Number]
	weakRead := o.reading.Confidence < .73 &&
		(o.reading.Confidence < .69 || p.SequenceNumber != o.reading.Number || verification < .89)
	if len(o.appearance) != appearanceWidth*appearanceHeight || len(o.reading.Number) < 3 || weakRead || verification < .75 || p.Score < .29 {
		return
	}
	samples := t.appearanceSamples
	if n := len(samples); n > 0 && o.at.Sub(samples[n-1].at) < time.Second {
		if o.weight > samples[n-1].weight {
			samples[n-1] = o
		}
		return
	}
	if len(samples) == appearanceSampleLimit {
		copy(samples, samples[1:])
		samples = samples[:appearanceSampleLimit-1]
	}
	t.appearanceSamples = append(samples, o)
}

// Give a possible continuation a few more OCR attempts before publishing a second record.
func waitingForAppearance(next *plateTrack, active, recent []*plateTrack) bool {
	if next.sent != 0 || next.support == 0 || len(next.best.reading.Number) < 3 || len(next.best.appearance) != appearanceWidth*appearanceHeight {
		return false
	}
	if !next.rejoinWaitAt.IsZero() {
		return next.last.Sub(next.rejoinWaitAt) < 16*time.Second
	}
	for _, tracks := range [][]*plateTrack{active, recent} {
		for _, old := range tracks {
			if old == nil || old == next || old.sent == 0 || !old.hasVerification {
				continue
			}
			gap := next.first.Sub(old.last)
			number, prior := next.best.reading.Number, old.best.reading.Number
			if old.possibleTurnContinuation(next, gap) && next.last.Sub(next.first) < 3*time.Second {
				return true
			}
			if number != prior {
				// A briefly lost plate can first be read with one wrong digit.
				// Wait for OCR to settle before publishing this nearby fragment.
				if len(number) == 3 && next.last.Sub(next.first) < trackRejoinGap &&
					gap > 0 && gap <= 1500*time.Millisecond && stationaryDistance(old.box, next.firstBox) <= .35 &&
					old.support >= 8 && !old.ambiguous && old.localized[prior] >= .85 &&
					old.votes[prior].wideVerification >= .95 && old.numberVerified() && oneDigitDiffers(number, prior) {
					return true
				}
				if len(number) == 4 && oneDigitDiffers(number, prior) && old.followingPositionMatches(next, gap) {
					// Give later OCR a chance to resolve one uncertain digit.
					// This alone never permits joining tracks.
					next.rejoinWaitAt = next.last
					return true
				}
				continue
			}
			if !old.possibleFollowing(next, gap) && !old.longFollowingPosition(next, gap) && (len(old.best.appearance) != appearanceWidth*appearanceHeight ||
				gap > appearanceMaxGap || old.misses == 0 && gap < 0 || gap < -2*time.Second || !canWaitAtScale(old.best, next.best)) {
				continue
			}
			next.rejoinWaitAt = next.last
			return true
		}
	}
	return false
}

func (t *plateTrack) rejoinByAppearance(next *plateTrack, gap time.Duration) bool {
	older, newer := t.best, next.best
	if gap > appearanceMaxGap || gap < -2*time.Second || len(older.reading.Number) < 3 ||
		len(older.appearance) != appearanceWidth*appearanceHeight || len(newer.appearance) != appearanceWidth*appearanceHeight ||
		!t.hasVerification || !next.hasVerification || !t.numberVerified() || !next.numberVerified() ||
		max(t.support, next.support) < 2 {
		return false
	}
	if gap <= 0 && (t.misses == 0 || !next.last.After(t.last) || len(next.overlapFrames(t.last)) == 0 ||
		min(t.support, next.support) < 3 || stationaryDistance(older.box, newer.box) > .30) {
		return false
	}
	if (gap > 16*time.Second || len(older.reading.Number) == 3) && min(t.support, next.support) < 3 {
		return false
	}
	// A modest representative confidence can hide much stronger readings of
	// the same car. Require the repeated checks and two independent image pairs.
	if min(older.reading.Confidence, newer.reading.Confidence) < .74 {
		return gap > 0 && t.stronglyVerifiedContinuation() && next.stronglyVerifiedContinuation() &&
			max(older.reading.Confidence, newer.reading.Confidence) >= .89 && t.rejoinWithTwoViews(next, gap)
	}
	if matchingAppearance(older, newer, gap) {
		return true
	}
	for _, a := range t.appearanceSamples {
		if a.reading.Number != older.reading.Number {
			continue
		}
		for _, b := range next.appearanceSamples {
			if b.reading.Number == newer.reading.Number && matchingAppearance(a, b, gap) {
				return true
			}
		}
	}
	return t.rejoinWithTwoViews(next, gap)
}

func (t *plateTrack) rejoinWithTwoViews(next *plateTrack, gap time.Duration) bool {
	if gap <= 0 || len(t.best.reading.Number) != 4 || min(t.support, next.support) < 4 ||
		stationaryDistance(t.best.box, next.best.box) > 1.5 {
		return false
	}
	// A single comparison can be influenced by illumination and crop position.
	// Require support from two independently captured images on both sides.
	var firstA, firstB time.Time
	var sharedA, sharedB bool
	kana := t.best.reading.Kana
	serial := t.best.reading.Number
	// For a medium gap, repeated kana and strong serial reads can corroborate
	// two vehicle views whose lighting has changed.
	useKana := gap > 16*time.Second && gap <= 45*time.Second && kana != "" && next.best.reading.Kana == kana &&
		min(t.best.reading.Confidence, next.best.reading.Confidence) >= .89 &&
		min(t.localized[serial], next.localized[serial]) >= .90 &&
		t.stronglyVerifiedContinuation() && next.stronglyVerifiedContinuation() &&
		consistentAppearanceKana(t.appearanceSamples, serial, kana) && consistentAppearanceKana(next.appearanceSamples, serial, kana)
	for _, a := range t.appearanceSamples {
		if a.reading.Number != t.best.reading.Number || len(a.appearance) != appearanceWidth*appearanceHeight {
			continue
		}
		for _, b := range next.appearanceSamples {
			if b.reading.Number != t.best.reading.Number || len(b.appearance) != appearanceWidth*appearanceHeight {
				continue
			}
			if firstA.Equal(a.at) && firstB.Equal(b.at) {
				continue
			}
			distance := stationaryDistance(a.box, b.box)
			if distance > 1.25 || gap > 60*time.Second && (distance > .85 || min(t.support, next.support) < 6) {
				continue
			}
			body, whole := .72, .75
			if gap > 60*time.Second {
				body, whole = .80, .81
			}
			if gap > 16*time.Second && washedOutNearPlate(a.appearance) && washedOutNearPlate(b.appearance) {
				continue
			}
			matches := appearanceMatches(a.appearance, b.appearance, 7, 1, 34, 16, 14, 4, body) &&
				appearanceMatches(a.appearance, b.appearance, 5, 5, 37, 19, 11, 9, whole)
			if !matches && !(useKana && distance <= .60 && a.reading.Kana == kana && b.reading.Kana == kana &&
				appearanceMatches(a.appearance, b.appearance, 7, 1, 34, 16, 14, 4, .53) &&
				appearanceMatches(a.appearance, b.appearance, 5, 5, 37, 19, 11, 9, .81)) {
				continue
			}
			if firstA.IsZero() {
				firstA, firstB = a.at, b.at
				continue
			}
			sameA, sameB := firstA.Equal(a.at), firstB.Equal(b.at)
			if !sameA && !sameB {
				return true
			}
			// Two matches sharing opposite ends of the first match also use
			// distinct images. The first match need not be part of the pair.
			sharedA, sharedB = sharedA || sameA, sharedB || sameB
			if sharedA && sharedB {
				return true
			}
		}
	}
	return false
}

func consistentAppearanceKana(views []observation, number, kana string) bool {
	var last time.Time
	matches := 0
	for _, view := range views {
		if view.reading.Number != number || view.reading.Kana == "" || view.box[2] < 45 {
			continue
		}
		if view.reading.Kana != kana {
			return false
		}
		if view.at.After(last) {
			matches++
			last = view.at
		}
	}
	return matches >= 3
}

func matchingAppearance(a, b observation, gap time.Duration) bool {
	// Similar glare in both crops can hide differences between vehicles.
	if gap > 16*time.Second && washedOutNearPlate(a.appearance) && washedOutNearPlate(b.appearance) {
		return false
	}
	distance := stationaryDistance(a.box, b.box)
	if len(a.reading.Number) == 3 {
		return gap >= 0 && gap <= 30*time.Second && distance <= .5 && min(a.reading.Confidence, b.reading.Confidence) >= .87 &&
			appearanceMatches(a.appearance, b.appearance, 7, 1, 34, 11, 14, 4, .78) &&
			appearanceMatches(a.appearance, b.appearance, 5, 5, 37, 19, 11, 9, .84)
	}
	if distance > 2.65 && (gap > 300*time.Millisecond || distance > 4.5) {
		return false
	}
	if gap <= 0 {
		return distance <= .35 && appearanceMatches(a.appearance, b.appearance, 7, 1, 34, 16, 14, 4, .77) &&
			appearanceMatches(a.appearance, b.appearance, 5, 5, 37, 19, 11, 9, .88)
	}
	body, whole := .70, .75
	if gap > 16*time.Second {
		body, whole = .78, .82
	}
	if gap > 45*time.Second {
		body, whole = .84, .84
		if distance > 1.65 {
			return false
		}
	}
	ap, bp := a.appearance, b.appearance
	if min(a.reading.Confidence, b.reading.Confidence) < .81 {
		return gap > 2*time.Second && distance <= 1.65 && appearanceMatches(ap, bp, 7, 1, 34, 11, 14, 4, .85) &&
			appearanceMatches(ap, bp, 5, 5, 37, 19, 11, 9, .71)
	}
	return appearanceMatches(ap, bp, 7, 1, 34, 16, 14, 4, body) &&
		appearanceMatches(ap, bp, 5, 5, 37, 19, 11, 9, whole) ||
		gap > 2*time.Second && distance <= 1.75 && appearanceMatches(ap, bp, 7, 1, 34, 11, 14, 4, body+.08) &&
			appearanceMatches(ap, bp, 5, 5, 37, 19, 11, 9, .61)
}

func washedOutNearPlate(pixels []byte) bool {
	if len(pixels) != appearanceWidth*appearanceHeight {
		return false
	}
	aroundPlate := pixels[13*appearanceWidth:]
	clipped := 0
	for _, luma := range aroundPlate {
		if luma >= 240 {
			clipped++
		}
	}
	return clipped*5 >= len(aroundPlate)
}

// Two patches of glare can leave strong edges around the plate while hiding
// the strokes of a digit. Check where the glare extends into the number line.
func digitBandObscured(pixels []byte) bool {
	if len(pixels) != appearanceWidth*appearanceHeight {
		return false
	}
	columns := [...]int{17, 21, 27, 31}
	var upper [4]int
	for i, x := range columns {
		for row := 14; row < 17; row++ {
			for _, luma := range pixels[row*appearanceWidth+x : row*appearanceWidth+x+4] {
				if luma >= 245 {
					upper[i]++
				}
			}
		}
	}
	if min(upper[0], upper[3]) < 7 || min(upper[1], upper[2]) > 1 ||
		max(upper[0], upper[1], upper[2], upper[3]) != 12 {
		return false
	}
	for i, x := range columns {
		if upper[i] < 10 {
			continue
		}
		clipped, dark := 0, 0
		for row := 17; row < 23; row++ {
			for _, luma := range pixels[row*appearanceWidth+x : row*appearanceWidth+x+4] {
				if luma >= 245 {
					clipped++
				} else if luma <= 185 {
					dark++
				}
			}
		}
		if clipped >= 7 && dark <= 1 {
			return true
		}
	}
	return false
}

// Compare luminance patterns while allowing a small shift caused by jitter in the crop.
// matchFastSingleFrame compares the vehicle around two independently read plates.
// canRejoin checks the direction, displacement and size before calling this method.
func (t *plateTrack) matchFastSingleFrame(next *plateTrack, gap time.Duration, conflicts int) bool {
	if gap > 175*time.Millisecond || conflicts != 0 || t.frames != 1 || next.frames != 1 {
		return false
	}
	number := t.best.reading.Number
	a, b := t.votes[number], next.votes[number]
	if !a.localizedProof || !b.localizedProof || min(a.wideVerification, b.wideVerification) < .98 {
		return false
	}
	body, whole := .80, .80
	switch len(number) {
	case 3:
		body, whole = .90, .86
	case 4:
	default:
		return false
	}
	x, y := t.best.appearance, next.best.appearance
	if len(x) != appearanceWidth*appearanceHeight || len(y) != appearanceWidth*appearanceHeight {
		return false
	}
	if appearanceMatches(x, y, 7, 1, 34, 16, 14, 4, body) &&
		appearanceMatches(x, y, 5, 5, 37, 19, 11, 9, whole) {
		return true
	}
	// For adjacent three-digit reads, require both regions to agree without
	// shifting either crop, while preserving all motion and OCR checks above.
	return len(number) == 3 && gap <= 125*time.Millisecond &&
		alignedAppearanceMatches(x, y, 7, 1, 34, 16, .885) &&
		alignedAppearanceMatches(x, y, 5, 5, 37, 19, .875)
}

func alignedAppearanceMatches(a, b []byte, col, row, width, height int, minimum float64) bool {
	return appearanceMatches(a, b[row*appearanceWidth+col:], col, row, width, height, 0, 0, minimum)
}

func appearanceMatches(a, b []byte, col, row, w, h, xShift, yShift int, minimum float64) bool {
	area := w * h
	var sumA, squareA int
	for y := range h {
		start := (row+y)*appearanceWidth + col
		for _, px := range a[start : start+w] {
			x := int(px)
			sumA += x
			squareA += x * x
		}
	}
	varianceA := area*squareA - sumA*sumA
	if varianceA < area*area*9 {
		return false
	}
	for dy := 0; dy <= yShift; dy++ {
		for dx := 0; dx <= xShift; dx++ {
			var sumB, squareB, dot int
			for y := range h {
				i, j := (row+y)*appearanceWidth+col, (dy+y)*appearanceWidth+dx
				ar, br := a[i:i+w], b[j:j+w]
				for k, px := range ar {
					p, q := int(px), int(br[k])
					sumB += q
					squareB += q * q
					dot += p * q
				}
			}
			varianceB := area*squareB - sumB*sumB
			covariance := area*dot - sumA*sumB
			if varianceB >= area*area*9 && covariance > 0 && float64(covariance) >= minimum*math.Sqrt(float64(varianceA)*float64(varianceB)) {
				return true
			}
		}
	}
	return false
}

func (t *plateTrack) overlapFrames(last time.Time) []trackFrame {
	if len(t.startFrames) == t.frames {
		return t.startFrames
	}
	// A complete suffix is necessary to count an overlap only once.
	if tail := t.recentFrames; len(tail) > 0 && !tail[0].at.After(last) {
		return tail
	}
	return nil
}

func intersectionOverUnion(a, b [4]int) float64 {
	intersection := max(0, min(a[0]+a[2], b[0]+b[2])-max(a[0], b[0])) * max(0, min(a[1]+a[3], b[1]+b[3])-max(a[1], b[1]))
	union := a[2]*a[3] + b[2]*b[3] - intersection
	return float64(intersection) / float64(max(1, union))
}

func canWaitAtScale(older, newer observation) bool {
	if stationaryDistance(older.box, newer.box) <= 3.4 {
		return true
	}
	if len(older.reading.Number) != 4 || older.reading.Confidence < .87 {
		return false
	}
	a, b := older.box, newer.box
	width := float64(max(a[2], b[2]))
	if min(a[2], b[2]) < 35 || float64(min(a[2], b[2])) < .30*width {
		return false
	}
	ax, ay := center(a)
	bx, by := center(b)
	return math.Hypot(ax-bx, ay-by) < 2.5*width
}
