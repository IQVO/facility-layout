package usecases_test

import (
	"context"
	"testing"

	"github.com/claudioed/facility-layout/internal/application/ports"
	"github.com/claudioed/facility-layout/internal/application/usecases"
	"github.com/claudioed/facility-layout/internal/domain/aisle"
	"github.com/claudioed/facility-layout/internal/domain/shared"
	"github.com/claudioed/facility-layout/internal/domain/zone"
)

const accessAisleID = "WH1-STOR-AMB-A07"

// bracketUnitOfWork reports whether a write or a publish ran inside it.
type bracketUnitOfWork struct {
	runs   int
	inside bool
}

func (u *bracketUnitOfWork) Execute(ctx context.Context, fn func(ctx context.Context) error) error {
	u.runs++
	u.inside = true
	defer func() { u.inside = false }()
	return fn(ctx)
}

// countingAisleRepo counts the two write paths over the in-memory repo and
// remembers whether each ran inside the unit of work.
type countingAisleRepo struct {
	ports.AisleRepo
	uow                 *bracketUnitOfWork
	saves, profileSaves int
	profileSaveOutside  bool
	profileErr          error
}

func (r *countingAisleRepo) Save(ctx context.Context, a *aisle.Aisle) error {
	r.saves++
	return r.AisleRepo.Save(ctx, a)
}

func (r *countingAisleRepo) SaveAccessProfile(ctx context.Context, a *aisle.Aisle) error {
	r.profileSaves++
	if r.uow != nil && !r.uow.inside {
		r.profileSaveOutside = true
	}
	if r.profileErr != nil {
		return r.profileErr
	}
	return r.AisleRepo.SaveAccessProfile(ctx, a)
}

// insideUnitOfWorkPublisher fails the test when it publishes outside the unit
// of work, and can be told to fail.
type insideUnitOfWorkPublisher struct {
	ports.EventPublisher
	uow     *bracketUnitOfWork
	outside bool
	err     error
}

func (p *insideUnitOfWorkPublisher) Publish(ctx context.Context, e shared.DomainEvent) error {
	if !p.uow.inside {
		p.outside = true
	}
	if p.err != nil {
		return p.err
	}
	return p.EventPublisher.Publish(ctx, e)
}

type accessProfileRig struct {
	h     *harness
	uc    *usecases.DeclareAisleAccessProfile
	repo  *countingAisleRepo
	uow   *bracketUnitOfWork
	pub   *insideUnitOfWorkPublisher
	start int
}

func newAccessProfileRig(t *testing.T) *accessProfileRig {
	t.Helper()
	h := newHarness(t)
	h.seedAmbientAisle()
	uow := &bracketUnitOfWork{}
	repo := &countingAisleRepo{AisleRepo: h.aisles, uow: uow}
	pub := &insideUnitOfWorkPublisher{EventPublisher: h.publisher, uow: uow}
	uc := &usecases.DeclareAisleAccessProfile{Zones: h.zones, Aisles: repo, Events: pub, Clock: h.clock, UnitOfWork: uow}
	return &accessProfileRig{h: h, uc: uc, repo: repo, uow: uow, pub: pub, start: len(h.publisher.Events())}
}

func (r *accessProfileRig) declare(p aisle.AccessProfile) (*aisle.Aisle, error) {
	return r.uc.Execute(r.h.ctx(), accessAisleID, p)
}

func (r *accessProfileRig) declarations() []shared.AisleAccessProfileDeclared {
	var out []shared.AisleAccessProfileDeclared
	for _, e := range r.h.publisher.Events() {
		if d, ok := e.(shared.AisleAccessProfileDeclared); ok {
			out = append(out, d)
		}
	}
	return out
}

func (r *accessProfileRig) stored() aisle.AccessProfile {
	r.h.t.Helper()
	a, err := r.h.aisles.FindByID(r.h.ctx(), accessAisleID)
	if err != nil || a == nil {
		r.h.t.Fatalf("stored aisle: %v", err)
	}
	return a.AccessProfile()
}

// assertNothingHappened proves a refused or no-op declaration wrote and
// announced nothing.
func (r *accessProfileRig) assertNothingHappened(t *testing.T) {
	t.Helper()
	if r.repo.profileSaves != 0 || r.repo.saves != 0 {
		t.Fatalf("writes = %d profile saves, %d saves, want 0 and 0", r.repo.profileSaves, r.repo.saves)
	}
	if got := len(r.h.publisher.Events()) - r.start; got != 0 {
		t.Fatalf("published %d events, want 0: %v", got, r.h.publishedEventNames())
	}
}

var liftLowProfile = aisle.AccessProfile{
	Default: shared.AccessClassLiftLow,
	Levels:  map[string]shared.AccessClass{"01": shared.AccessClassFloor, "06": shared.AccessClassLiftHigh},
}

func TestDeclareAisleAccessProfile(t *testing.T) {
	t.Run("a change saves the profile once and publishes exactly one AisleAccessProfileDeclared", testDeclareAccessProfileChange)
	t.Run("the write and the event run inside the unit of work, profile path only", testDeclareAccessProfileUnitOfWork)
	t.Run("declaring the profile the aisle has writes nothing and publishes nothing", testDeclareAccessProfileNoOp)
	t.Run("an empty profile clears and announces a profile with neither field", testDeclareAccessProfileClear)
	t.Run("an empty profile on an aisle that never had one is a no-op", testDeclareAccessProfileClearNothing)
	t.Run("an unknown aisle is the aisle-not-found error", testDeclareAccessProfileUnknownAisle)
	t.Run("an aisle that vanishes before the write is the aisle-not-found error", testDeclareAccessProfileVanished)
	t.Run("an invalid profile is refused before anything is written", testDeclareAccessProfileInvalid)
	t.Run("a decommissioned aisle refuses", testDeclareAccessProfileDecommissioned)
	t.Run("a missing zone is the zone-not-found error and writes nothing", testDeclareAccessProfileMissingZone)
	t.Run("a failed write and a failed publish surface the error", testDeclareAccessProfileFailures)
}

func testDeclareAccessProfileChange(t *testing.T) {
	r := newAccessProfileRig(t)

	a, err := r.declare(liftLowProfile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !a.AccessProfile().Equal(liftLowProfile) {
		t.Fatalf("returned aisle profile = %+v", a.AccessProfile())
	}
	if r.repo.profileSaves != 1 || r.repo.saves != 0 {
		t.Fatalf("profile saves = %d, saves = %d, want 1 and 0", r.repo.profileSaves, r.repo.saves)
	}
	if got := len(r.h.publisher.Events()) - r.start; got != 1 {
		t.Fatalf("published %d events for one change, want 1: %v", got, r.h.publishedEventNames())
	}
	assertAccessProfileEvent(t, r)
	if !r.stored().Equal(liftLowProfile) {
		t.Fatalf("not persisted: %+v", r.stored())
	}

	// A second, different declaration is a second fact, replacing the whole profile.
	if _, err := r.declare(aisle.AccessProfile{Default: shared.AccessClassVNA}); err != nil {
		t.Fatalf("second declaration: %v", err)
	}
	d := r.declarations()
	if len(d) != 2 || r.repo.profileSaves != 2 {
		t.Fatalf("after a second change: events = %d profile saves = %d, want 2 and 2", len(d), r.repo.profileSaves)
	}
	if d[1].AccessClass != shared.AccessClassVNA || len(d[1].LevelAccess) != 0 {
		t.Fatalf("second event = %q / %v, want VNA and no levels", d[1].AccessClass, d[1].LevelAccess)
	}
}

// assertAccessProfileEvent checks the one event of the first declaration
// carries the aisle's identity, the declared profile and the clock's instant.
func assertAccessProfileEvent(t *testing.T, r *accessProfileRig) {
	t.Helper()
	d := r.declarations()
	if len(d) != 1 {
		t.Fatalf("AisleAccessProfileDeclared count = %d, want 1", len(d))
	}
	e := d[0]
	if e.AisleID != accessAisleID || e.ZoneID != "WH1-STOR-AMB" || e.SiteCode != "WH1" {
		t.Fatalf("event identity = %q / %q / %q", e.AisleID, e.ZoneID, e.SiteCode)
	}
	if e.AccessClass != shared.AccessClassLiftLow || len(e.LevelAccess) != 2 ||
		e.LevelAccess["01"] != shared.AccessClassFloor || e.LevelAccess["06"] != shared.AccessClassLiftHigh {
		t.Fatalf("event profile = %q / %v", e.AccessClass, e.LevelAccess)
	}
	if !e.DeclaredAt.Equal(fixedNow) || !e.OccurredAt().Equal(fixedNow) {
		t.Fatalf("declaredAt = %v, want the clock's %v", e.DeclaredAt, fixedNow)
	}
}

func testDeclareAccessProfileUnitOfWork(t *testing.T) {
	r := newAccessProfileRig(t)
	if _, err := r.declare(liftLowProfile); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.uow.runs != 1 {
		t.Fatalf("unit of work ran %d times, want 1", r.uow.runs)
	}
	if r.repo.profileSaveOutside || r.pub.outside {
		t.Fatalf("write outside the unit of work: save=%v publish=%v", r.repo.profileSaveOutside, r.pub.outside)
	}
	// A refused or no-op declaration opens no unit of work at all.
	if _, err := r.declare(liftLowProfile); err != nil {
		t.Fatalf("re-declare: %v", err)
	}
	if r.uow.runs != 1 {
		t.Fatalf("a no-op opened a unit of work: runs = %d", r.uow.runs)
	}
}

func testDeclareAccessProfileNoOp(t *testing.T) {
	r := newAccessProfileRig(t)
	if _, err := r.declare(liftLowProfile); err != nil {
		t.Fatalf("seed declaration: %v", err)
	}
	before := len(r.h.publisher.Events())
	// Same profile again, and the same profile built with a fresh map.
	same := aisle.AccessProfile{
		Default: shared.AccessClassLiftLow,
		Levels:  map[string]shared.AccessClass{"06": shared.AccessClassLiftHigh, "01": shared.AccessClassFloor},
	}
	for _, p := range []aisle.AccessProfile{liftLowProfile, same} {
		a, err := r.declare(p)
		if err != nil || a == nil {
			t.Fatalf("a re-declaration must return the aisle, not an error: %v %v", a, err)
		}
	}
	if r.repo.profileSaves != 1 || len(r.h.publisher.Events()) != before || len(r.declarations()) != 1 {
		t.Fatalf("a no-op wrote or announced: profile saves = %d, events = %d (was %d)", r.repo.profileSaves, len(r.declarations()), before)
	}
}

func testDeclareAccessProfileClear(t *testing.T) {
	r := newAccessProfileRig(t)
	if _, err := r.declare(liftLowProfile); err != nil {
		t.Fatalf("seed declaration: %v", err)
	}
	if _, err := r.declare(aisle.AccessProfile{}); err != nil {
		t.Fatalf("clear: %v", err)
	}
	d := r.declarations()
	if len(d) != 2 {
		t.Fatalf("a cleared requirement must be announced: events = %d, want 2", len(d))
	}
	if d[1].AccessClass != "" || len(d[1].LevelAccess) != 0 || d[1].AisleID != accessAisleID {
		t.Fatalf("cleared event = %+v", d[1])
	}
	if !r.stored().IsEmpty() {
		t.Fatalf("not cleared: %+v", r.stored())
	}
}

func testDeclareAccessProfileClearNothing(t *testing.T) {
	r := newAccessProfileRig(t)
	for _, p := range []aisle.AccessProfile{{}, {Levels: map[string]shared.AccessClass{}}} {
		if _, err := r.declare(p); err != nil {
			t.Fatalf("clear of nothing: %v", err)
		}
	}
	r.assertNothingHappened(t)
	if r.uow.runs != 0 {
		t.Fatalf("a no-op opened a unit of work")
	}
}

func testDeclareAccessProfileUnknownAisle(t *testing.T) {
	r := newAccessProfileRig(t)
	_, err := r.uc.Execute(r.h.ctx(), "WH1-STOR-AMB-A99", liftLowProfile)
	assertErrorIs(t, err, usecases.ErrAisleNotFound)
	r.assertNothingHappened(t)
}

func testDeclareAccessProfileVanished(t *testing.T) {
	r := newAccessProfileRig(t)
	r.repo.profileErr = ports.ErrNotFound
	_, err := r.declare(liftLowProfile)
	assertErrorIs(t, err, usecases.ErrAisleNotFound)
	if got := len(r.h.publisher.Events()) - r.start; got != 0 {
		t.Fatalf("published %d events after a lost row, want 0", got)
	}
}

func testDeclareAccessProfileInvalid(t *testing.T) {
	r := newAccessProfileRig(t)
	levels := func(k string, c shared.AccessClass) map[string]shared.AccessClass {
		return map[string]shared.AccessClass{k: c}
	}
	tooMany := map[string]shared.AccessClass{}
	for i := 0; i <= aisle.MaxLevelAccessEntries; i++ {
		tooMany[string(rune('A'+i/26))+string(rune('A'+i%26))] = shared.AccessClassStep
	}
	cases := []struct {
		name string
		p    aisle.AccessProfile
		want error
	}{
		{"unknown default", aisle.AccessProfile{Default: "FORKLIFT"}, shared.ErrUnknownAccessClass},
		{"lower-case default", aisle.AccessProfile{Default: "lift_low"}, shared.ErrUnknownAccessClass},
		{"unknown level value", aisle.AccessProfile{Levels: levels("01", "TALL")}, shared.ErrUnknownAccessClass},
		{"empty level value", aisle.AccessProfile{Levels: levels("01", "")}, shared.ErrUnknownAccessClass},
		{"lower-case level key", aisle.AccessProfile{Levels: levels("a1", shared.AccessClassStep)}, aisle.ErrInvalidLevelAccess},
		{"empty level key", aisle.AccessProfile{Levels: levels("", shared.AccessClassStep)}, aisle.ErrInvalidLevelAccess},
		{"level key with a hyphen", aisle.AccessProfile{Levels: levels("0-1", shared.AccessClassStep)}, aisle.ErrInvalidLevelAccess},
		{"65 levels", aisle.AccessProfile{Levels: tooMany}, aisle.ErrInvalidLevelAccess},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := r.declare(tc.p)
			assertErrorIs(t, err, tc.want)
		})
	}
	r.assertNothingHappened(t)
	if !r.stored().IsEmpty() {
		t.Fatalf("a refused profile changed the aisle: %+v", r.stored())
	}
}

func testDeclareAccessProfileDecommissioned(t *testing.T) {
	r := newAccessProfileRig(t)
	a, err := r.h.aisles.FindByID(r.h.ctx(), accessAisleID)
	if err != nil || a == nil {
		t.Fatalf("seed aisle: %v", err)
	}
	if err := a.Decommission(); err != nil {
		t.Fatalf("decommission: %v", err)
	}
	if err := r.h.aisles.Save(r.h.ctx(), a); err != nil {
		t.Fatalf("save decommissioned: %v", err)
	}
	_, err = r.declare(liftLowProfile)
	assertErrorIs(t, err, aisle.ErrAisleDecommissioned)
	r.assertNothingHappened(t)
}

// missingZoneRepo answers every lookup with no zone.
type missingZoneRepo struct{ ports.ZoneRepo }

func (missingZoneRepo) FindByID(context.Context, string) (*zone.Zone, error) { return nil, nil }

func testDeclareAccessProfileMissingZone(t *testing.T) {
	r := newAccessProfileRig(t)
	r.uc.Zones = missingZoneRepo{ZoneRepo: r.h.zones}
	_, err := r.declare(liftLowProfile)
	assertErrorIs(t, err, usecases.ErrZoneNotFound)
	r.assertNothingHappened(t)

	r = newAccessProfileRig(t)
	r.uc.Zones = &faultyZoneRepo{ZoneRepo: r.h.zones, failFind: true}
	_, err = r.declare(liftLowProfile)
	assertErrorIs(t, err, errBoom)
	r.assertNothingHappened(t)
}

func testDeclareAccessProfileFailures(t *testing.T) {
	r := newAccessProfileRig(t)
	r.repo.profileErr = errBoom
	_, err := r.declare(liftLowProfile)
	assertErrorIs(t, err, errBoom)
	if got := len(r.h.publisher.Events()) - r.start; got != 0 {
		t.Fatalf("published %d events after a failed write, want 0", got)
	}

	r = newAccessProfileRig(t)
	r.pub.err = errBoom
	_, err = r.declare(liftLowProfile)
	assertErrorIs(t, err, errBoom)

	r = newAccessProfileRig(t)
	r.uc.Aisles = &faultyAisleRepo{AisleRepo: r.h.aisles, failFind: true}
	_, err = r.declare(liftLowProfile)
	assertErrorIs(t, err, errBoom)
}
