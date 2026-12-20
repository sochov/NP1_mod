package platesensor

import (
	"strconv"
	"testing"
	"time"

	"github.com/np1-control-center/ncc/internal/plate"
)

func TestFollowingJoinsOnlyCorroboratedSerials(t *testing.T) {
	position := [4]int{860, 565, 85, 46}
	at := time.Unix(100, 0)
	oldImage, nextImage := makeAppearanceForTest(77), makeAppearanceForTest(79)
	for _, tc := range []struct {
		name   string
		gap    time.Duration
		edit   func(previous, next *EnginePlate)
		joined bool
	}{
		{name: "continued despite different lighting", gap: 138 * time.Second, joined: true},
		{name: "one weak field can differ", gap: 40 * time.Second, joined: true, edit: func(a, b *EnginePlate) {
			a.Reading.Kana, b.Reading.Kana = "あ", "か"
		}},
		{name: "different well-read metadata", gap: 40 * time.Second, edit: func(a, b *EnginePlate) {
			a.Reading.Region, b.Reading.Region = "横浜", "相模"
			a.Reading.Class, b.Reading.Class = "505", "300"
		}},
		{name: "late return", gap: 15 * time.Minute},
		{name: "different position", gap: 40 * time.Second, edit: func(_, b *EnginePlate) {
			b.Box[0] = 1500
		}},
		{name: "number differs by one digit", gap: 40 * time.Second, edit: func(_, b *EnginePlate) {
			box := b.Box
			*b = verifiedPlateForRejoin("1239", box)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := verifiedPlateForRejoin("1234", position)
			next := verifiedPlateForRejoin("1234", position)
			if tc.edit != nil {
				tc.edit(&previous, &next)
			}
			previous.appearance, next.appearance = oldImage, nextImage
			old := observeFollowingTestTrack(at, previous, 25)
			old.sent = old.frames
			following := observeFollowingTestTrack(old.last.Add(tc.gap), next, 5)
			if got := old.canRejoin(following); got != tc.joined {
				t.Fatalf("continuation = %v, want %v", got, tc.joined)
			}
			if previous.Reading.Number != next.Reading.Number && !waitingForAppearance(following, nil, []*plateTrack{old}) {
				t.Fatal("published an uncertain initial reading without giving later OCR a chance")
			}
		})
	}
}

func TestShortFollowingWithMissingFieldsRequiresRepeatedDigitEvidence(t *testing.T) {
	const number = "531"
	observe := func(start time.Time, p EnginePlate, count int) *plateTrack {
		p.Localized = &plate.Reading{Number: p.Reading.Number, Confidence: .95}
		track := &plateTrack{first: start}
		for i := range count {
			sample := p
			if i >= 3 && i <= 5 && p.Reading.Class != "" {
				sample.Box[2] = plate.FieldMinWidth
			}
			at := start.Add(time.Duration(i) * 250 * time.Millisecond)
			track.observe(at, at, sample, strconv.Itoa(i), .60)
		}
		return track
	}
	for _, tc := range []struct {
		name            string
		gap             time.Duration
		changedNumber   string
		conflicting     bool
		tooFewFrames    bool
		singleDigitRead bool
		farther         bool
		joined          bool
	}{
		{name: "same serial and nearby return", gap: 20 * time.Second, joined: true},
		{name: "classification contradicts", gap: 20 * time.Second, conflicting: true},
		{name: "different serial", gap: 20 * time.Second, changedNumber: "581"},
		{name: "brief return", gap: 20 * time.Second, tooFewFrames: true},
		{name: "one independent digit check", gap: 20 * time.Second, singleDigitRead: true},
		{name: "separate positions", gap: 20 * time.Second, farther: true},
		{name: "new encounter much later", gap: 15 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Unix(100, 0)
			previous := verifiedPlateForRejoin(number, [4]int{860, 525, 58, 33})
			reading := number
			if tc.changedNumber != "" {
				reading = tc.changedNumber
			}
			current := verifiedPlateForRejoin(reading, [4]int{922, 532, 61, 35})
			if tc.conflicting {
				previous.Reading.Class, current.Reading.Class = "351", "751"
			}
			if tc.farther {
				current.Box[0] += 170
			}
			old := observe(start, previous, 40)
			old.sent = old.frames
			count := 10
			if tc.tooFewFrames {
				count = 6
			}
			next := observe(old.last.Add(tc.gap), current, count)
			if tc.conflicting {
				if _, conflicts := old.compareConfirmedFields(next); conflicts != 1 {
					t.Fatal("expected one confirmed classification conflict")
				}
			}
			if tc.singleDigitRead {
				next.localizedFrames[number] = [2]string{"0"}
			}
			from, until := old.first, next.last
			_, joined := rejoinTracksOnce([]*plateTrack{next}, []*plateTrack{old})
			if joined != tc.joined {
				t.Fatalf("continuation = %v, want %v", joined, tc.joined)
			}
			if joined && (!old.first.Equal(from) || !old.last.Equal(until) || old.frames != 50) {
				t.Fatal("following continuation lost part of the original interval")
			}
		})
	}
}

func TestFollowingKeepsLegibleFieldsWhenLaterFramesAreClipped(t *testing.T) {
	box := [4]int{860, 565, 85, 46}
	at := time.Unix(100, 0)
	clear := verifiedPlateForRejoin("4112", box)
	clear.appearance = makeAppearanceForTest(51)
	clear.Reading.Region, clear.Reading.Class, clear.Reading.Kana = "横浜", "505", "ら"
	old := observeFollowingTestTrack(at, clear, 25)
	old.sent = old.frames
	glare := clear
	glare.Reading.Kana = "ち"
	glare.appearance = append([]byte(nil), clear.appearance...)
	for row := 19; row < 24; row++ {
		for col := 13; col < 17; col++ {
			glare.appearance[row*appearanceWidth+col] = 245
		}
	}
	later := observeFollowingTestTrack(old.last.Add(43*time.Second), glare, 100)
	if !old.canRejoin(later) {
		t.Fatal("clipping prevented a continuation with the same verified serial")
	}
	old.join(later)
	d, ok := old.detection(true)
	if !ok || d.Reading.Region != "横浜" || d.Reading.Class != "505" || d.Reading.Kana != "ら" ||
		d.Track.Frames != 125 || !d.At.Equal(at) || !d.Track.LastSeen.Equal(later.last) {
		t.Fatalf("merged detection = %+v", d)
	}
}

func TestFollowingCanFinishOutsideTheForwardView(t *testing.T) {
	for _, tc := range []struct {
		name       string
		gap        time.Duration
		startX     int
		otherClass bool
		joined     bool
	}{
		{name: "resumes ahead and moves to the side", gap: 26 * time.Second, startX: 806, joined: true},
		{name: "first appears far to the side", gap: 26 * time.Second, startX: 388},
		{name: "different confirmed classification", gap: 26 * time.Second, startX: 806, otherClass: true},
		{name: "a later encounter", gap: 15 * time.Minute, startX: 806},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Unix(100, 0)
			first := verifiedPlateForRejoin("1234", [4]int{900, 515, 72, 47})
			first.Reading.Class = "505"
			old := observeFollowingTestTrack(start, first, 25)
			old.sent = old.frames
			firstAt := old.last.Add(tc.gap)
			resumed := &plateTrack{first: firstAt}
			resumed.observe(firstAt, firstAt, EnginePlate{Box: [4]int{tc.startX, 482, 45, 30}}, "opening", .60)
			for i := range 7 {
				p := verifiedPlateForRejoin("1234", [4]int{390 - 15*i, 524, 72, 48})
				p.Localized = &plate.Reading{Number: "1234", Confidence: .95}
				p.Reading.Class = "505"
				if tc.otherClass {
					p.Reading.Class = "300"
				}
				seen := firstAt.Add(time.Duration(i+1) * 125 * time.Millisecond)
				resumed.observe(seen, seen, p, strconv.Itoa(i+25), .60)
			}
			if joined := old.canRejoin(resumed); joined != tc.joined {
				t.Fatalf("continuation = %v, want %v", joined, tc.joined)
			}
		})
	}
}

func observeFollowingTestTrack(at time.Time, p EnginePlate, count int) *plateTrack {
	p.Localized = &plate.Reading{Number: p.Reading.Number, Confidence: .95}
	result := &plateTrack{first: at}
	for i := range count {
		seen := at.Add(time.Duration(i) * 250 * time.Millisecond)
		result.observe(seen, seen, p, strconv.Itoa(i), .60)
	}
	return result
}
