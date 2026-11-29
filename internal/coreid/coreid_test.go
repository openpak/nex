package coreid

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	accountv1 "github.com/openpak/account-api/openpak/account/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type counting struct {
	calls int
	known map[uint64]string
}

func (c *counting) Account(_ context.Context, pid uint64) (string, error) {
	c.calls++
	if a, ok := c.known[pid]; ok {
		return a, nil
	}
	return "", ErrNoLink
}

func (c *counting) PID(_ context.Context, account string) (uint64, error) {
	c.calls++
	for p, a := range c.known {
		if a == account {
			return p, nil
		}
	}
	return 0, ErrNoLink
}

func TestCacheTTLs(t *testing.T) {
	now := time.Unix(0, 0)
	l := &counting{known: map[uint64]string{1: "ACCT-1"}}
	c := &Cache{L: l, Now: func() time.Time { return now }}
	ctx := context.Background()
	if a, err := c.Account(ctx, 1); err != nil || a != "acct-1" {
		t.Fatal(a, err)
	}
	if p, err := c.PID(ctx, "acct-1"); err != nil || p != 1 || l.calls != 1 {
		t.Fatalf("reverse lookup not served from cache: %d %v calls %d", p, err, l.calls)
	}
	if _, err := c.Account(ctx, 2); !errors.Is(err, ErrNoLink) {
		t.Fatal(err)
	}
	l.known[2] = "acct-2"
	now = now.Add(10 * time.Second)
	if _, err := c.Account(ctx, 2); !errors.Is(err, ErrNoLink) {
		t.Fatal("negative answer should be cached for 30 s")
	}
	now = now.Add(31 * time.Second)
	if a, _ := c.Account(ctx, 2); a != "acct-2" {
		t.Fatal("a new link must be seen after the negative TTL")
	}
	calls := l.calls
	now = now.Add(4 * time.Minute)
	c.Account(ctx, 1)
	if l.calls != calls {
		t.Fatal("positive answer should live 5 minutes")
	}
	now = now.Add(2 * time.Minute)
	c.Account(ctx, 1)
	if l.calls != calls+1 {
		t.Fatal("positive answer should expire")
	}
}

func TestResolutionRejectsWidePIDs(t *testing.T) {
	r := &Resolution{}
	if _, err := r.Account(context.Background(), 1<<33); !errors.Is(err, ErrNoLink) {
		t.Fatal(err)
	}
}

type fakeLinksServer struct {
	accountv1.UnimplementedLinksServer
	bySubject map[string]string
	lastKey   string
}

func (f *fakeLinksServer) GetLinkBySubject(ctx context.Context, r *accountv1.GetLinkBySubjectRequest) (*accountv1.GetLinkBySubjectResponse, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok && len(md.Get("x-internal-key")) > 0 {
		f.lastKey = md.Get("x-internal-key")[0]
	}
	if a, ok := f.bySubject[r.GetNamespace()+":"+r.GetSubjectId()]; ok {
		return &accountv1.GetLinkBySubjectResponse{AccountId: a, SubjectId: r.GetSubjectId()}, nil
	}
	return nil, status.Error(codes.NotFound, "not found")
}

func (f *fakeLinksServer) GetActiveLinkByAccount(_ context.Context, r *accountv1.GetActiveLinkByAccountRequest) (*accountv1.GetLinkBySubjectResponse, error) {
	prefix := r.GetNamespace() + ":"
	for k, a := range f.bySubject {
		if a == r.GetAccountId() && len(k) > len(prefix) && k[:len(prefix)] == prefix {
			return &accountv1.GetLinkBySubjectResponse{AccountId: a, SubjectId: k[len(prefix):]}, nil
		}
	}
	return nil, status.Error(codes.NotFound, "not found")
}

func TestLinksSwitchResolver(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	const pid uint64 = 0x0102030405060708
	fake := &fakeLinksServer{bySubject: map[string]string{"switch:0102030405060708": "acct-sw-1"}}
	accountv1.RegisterLinksServer(srv, fake)
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)

	l, err := DialLinks(lis.Addr().String(), "core-secret", "switch")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	acc, err := l.Account(ctx, pid)
	if err != nil || acc != "acct-sw-1" || fake.lastKey != "core-secret" {
		t.Fatalf("Account: acc=%q err=%v key=%q", acc, err, fake.lastKey)
	}
	gotPID, err := l.PID(ctx, "acct-sw-1")
	if err != nil || gotPID != pid {
		t.Fatalf("PID: got=%x err=%v", gotPID, err)
	}
	if _, err := l.Account(ctx, 0x9999999999999999); !errors.Is(err, ErrNoLink) {
		t.Fatalf("expected ErrNoLink for unknown Switch PID, got %v", err)
	}
	if _, err := l.PID(ctx, "unknown"); !errors.Is(err, ErrNoLink) {
		t.Fatalf("expected ErrNoLink for unknown account, got %v", err)
	}
}
