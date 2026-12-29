package event

import (
	"encoding/json"
	"testing"
)

func TestComputeViewThreadsFrames(t *testing.T) {
	const wantWithThread = `[{"name":"main","frames":[]}]`
	const wantEmpty = `[]`

	tests := []struct {
		name string
		want string
		run  func() []ThreadView
	}{
		{
			name: "exception apple framework",
			want: wantWithThread,
			run: func() []ThreadView {
				e := EventException{
					Exception: Exception{
						Framework:  FrameworkApple,
						Exceptions: ExceptionUnits{{Type: "SIGSEGV", ExceptionUnitiOS: &ExceptionUnitiOS{Signal: "SIGSEGV"}}},
						Threads:    Threads{{Name: "main", Frames: Frames{}}},
					},
				}
				e.ComputeView()
				return e.Threads
			},
		},
		{
			name: "exception default framework",
			want: wantWithThread,
			run: func() []ThreadView {
				e := EventException{
					Exception: Exception{
						Exceptions: ExceptionUnits{{Type: "NullPointerException"}},
						Threads:    Threads{{Name: "main", Frames: Frames{}}},
					},
				}
				e.ComputeView()
				return e.Threads
			},
		},
		{
			name: "anr",
			want: wantWithThread,
			run: func() []ThreadView {
				e := EventANR{
					ANR: ANR{
						Exceptions: ExceptionUnits{{Type: "ANR"}},
						Threads:    Threads{{Name: "main", Frames: Frames{}}},
					},
				}
				e.ComputeView()
				return e.Threads
			},
		},
		{
			name: "exception zero threads",
			want: wantEmpty,
			run: func() []ThreadView {
				e := EventException{
					Exception: Exception{Exceptions: ExceptionUnits{{Type: "NullPointerException"}}},
				}
				e.ComputeView()
				return e.Threads
			},
		},
		{
			name: "anr zero threads",
			want: wantEmpty,
			run: func() []ThreadView {
				e := EventANR{ANR: ANR{Exceptions: ExceptionUnits{{Type: "ANR"}}}}
				e.ComputeView()
				return e.Threads
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.run())
			if err != nil {
				t.Fatalf("json.Marshal() error = %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("json.Marshal() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestAppleExceptionView(t *testing.T) {
	cases := []struct {
		name        string
		unit        ExceptionUnit
		wantName    string
		wantMessage string
	}{
		{
			name: "NSException has its name and reason",
			unit: ExceptionUnit{
				Type:             "NSRangeException",
				Message:          "index 1 beyond bounds for empty array",
				ExceptionUnitiOS: &ExceptionUnitiOS{Signal: "SIGABRT", ThreadName: "Thread 1 Crashed"},
			},
			wantName:    "NSRangeException",
			wantMessage: "index 1 beyond bounds for empty array",
		},
		{
			name: "Mach exception has its name and kernel code",
			unit: ExceptionUnit{
				Type:             "EXC_BAD_ACCESS",
				Message:          "KERN_INVALID_ADDRESS, subcode: 8",
				ExceptionUnitiOS: &ExceptionUnitiOS{Signal: "SIGSEGV", ThreadName: "Thread 1 Crashed"},
			},
			wantName:    "EXC_BAD_ACCESS",
			wantMessage: "KERN_INVALID_ADDRESS, subcode: 8",
		},
		{
			name: "NSException without a reason has neither",
			unit: ExceptionUnit{
				Type:             "NSRangeException",
				ExceptionUnitiOS: &ExceptionUnitiOS{Signal: "SIGABRT", ThreadName: "Thread 1 Crashed"},
			},
		},
		{
			name: "Mach exception without a message has neither",
			unit: ExceptionUnit{
				Type:             "EXC_CRASH",
				ExceptionUnitiOS: &ExceptionUnitiOS{Signal: "SIGABRT", ThreadName: "Thread 1 Crashed"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := EventException{Exception: Exception{
				Framework:  FrameworkApple,
				Exceptions: ExceptionUnits{tc.unit},
			}}
			e.ComputeView()

			if got := e.ExceptionView.Name; got != tc.wantName {
				t.Errorf("Expected name %q, but got %q", tc.wantName, got)
			}
			if got := e.ExceptionView.Message; got != tc.wantMessage {
				t.Errorf("Expected message %q, but got %q", tc.wantMessage, got)
			}
			if got, want := e.ExceptionView.Stacktrace, "Thread 1 Crashed:\n\n"; got != want {
				t.Errorf("Expected stacktrace %q, but got %q", want, got)
			}
		})
	}
}

func TestAppleErrorViewWithoutExceptions(t *testing.T) {
	e := EventException{Exception: Exception{
		Framework: FrameworkApple,
		Error:     &Error{Code: "NSCocoaErrorDomain"},
	}}
	e.ComputeView()

	if got := e.ExceptionView.Name; got != "" {
		t.Errorf("Expected empty name, but got %q", got)
	}
	if got := e.ExceptionView.Message; got != "" {
		t.Errorf("Expected empty message, but got %q", got)
	}
}
