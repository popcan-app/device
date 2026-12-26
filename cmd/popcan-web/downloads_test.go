package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

const jobsDump = `Job Scheduler State
Registered 5 jobs:
  JOB #u0a45/17: 5b3c2a @DownloadManager@com.example.one/com.android.providers.downloads/.DownloadJobService
    u0a45 tag=*job*/@DownloadManager@com.example.one
    Source: uid=u0a101 user=0 pkg=com.example.one
    JobInfo:
      Service: com.android.providers.downloads/.DownloadJobService
      Priority: DEFAULT
      Minimum latency: +4m2s113ms
    Restricted due to: none.

  JOB #u0a45/18: 1a @DownloadManager@com.example.two/com.android.providers.downloads/.DownloadJobService
    Source: uid=u0a102 user=0 pkg=com.example.two
    JobInfo:
      Service: com.android.providers.downloads/.DownloadJobService
      Minimum latency: +30s0ms

  JOB #u0a45/19: 1b @DownloadManager@com.example.one/com.android.providers.downloads/.DownloadJobService
    Source: uid=u0a101 user=0 pkg=com.example.one
    JobInfo:
      Service: com.android.providers.downloads/.DownloadJobService

  JOB #u10a45/3: 1c @DownloadManager@com.example.one/com.android.providers.downloads/.DownloadJobService
    Source: uid=u10a101 user=10 pkg=com.example.one
    JobInfo:
      Service: com.android.providers.downloads/.DownloadJobService
      Minimum latency: +1m0s0ms

  JOB #u0a45/-100: 1d com.android.providers.downloads/.DownloadIdleService
    Source: uid=u0a45 user=0 pkg=com.android.providers.downloads
    JobInfo:
      Service: com.android.providers.downloads/.DownloadIdleService
      Minimum latency: +12h0m0s0ms

Uid priority overrides:
`

type fakeJobs struct {
	calls []string
	fail  string
}

func (f *fakeJobs) run(_ context.Context, name string, args ...string) ([]byte, error) {
	call := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, call)
	if call == f.fail {
		return nil, errors.New("exit status 255")
	}
	if name == "dumpsys" {
		return []byte(jobsDump), nil
	}
	return nil, nil
}

func TestDownloadsOfAnAppStartAgain(t *testing.T) {
	const dump = "dumpsys jobscheduler com.android.providers.downloads"
	const run = "cmd jobscheduler run -u "
	for _, c := range []struct {
		name, params, fail string
		calls              []string
		want, code         string
	}{
		{"one app", `{"uids":[10101]}`, "", []string{dump, run + "0 com.android.providers.downloads 17"}, `{"started":1}`, ""},
		{"a clone", `{"uids":[1010101]}`, "", []string{dump, run + "10 com.android.providers.downloads 3"}, `{"started":1}`, ""},
		{"nothing waits", `{"uids":[10045,10999]}`, "", []string{dump}, `{"started":0}`, ""},
		{
			"one is gone", `{"uids":[10101,10102]}`, run + "0 com.android.providers.downloads 17",
			[]string{dump, run + "0 com.android.providers.downloads 17", run + "0 com.android.providers.downloads 18"}, `{"started":1}`, "",
		},
		{"no uids", `{}`, "", nil, "", "bad_params"},
		{"no scheduler", `{"uids":[10101]}`, dump, []string{dump}, "", "internal"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeJobs{fail: c.fail}
			o := &ops{downloads: &downloads{run: f.run}}
			r, err := o.call(t.Context(), "downloads.retry", json.RawMessage(c.params))
			if !slices.Equal(f.calls, c.calls) {
				t.Errorf("ran %q, want %q", f.calls, c.calls)
			}
			if c.code != "" {
				if e, ok := errors.AsType[*failure](err); !ok || e.Code != c.code {
					t.Fatalf("answered %v, want %s", err, c.code)
				}
				return
			}
			got, _ := json.Marshal(r)
			if err != nil || string(got) != c.want {
				t.Errorf("answered %s, %v; want %s", got, err, c.want)
			}
		})
	}
}

func FuzzWaitingDownloads(f *testing.F) {
	f.Add([]byte(jobsDump))
	f.Fuzz(func(t *testing.T, dump []byte) {
		for _, j := range waitingDownloads(dump) {
			if j.app < firstApp || j.user < 0 {
				t.Fatalf("%+v", j)
			}
		}
	})
}
