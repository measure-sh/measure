package alertmsg

import "testing"

func TestCrashSpikeMessage(t *testing.T) {
	got := CrashSpikeMessage("Foo.kt", "<init>", "x < 1")
	want := "Foo.kt: <init>() - x < 1"
	if got != want {
		t.Errorf("CrashSpikeMessage = %q, want %q", got, want)
	}
}

func TestCrashSpikeMessageKeepsSwiftAndObjCMethodNames(t *testing.T) {
	t.Run("keeps a Swift signature as it is", func(t *testing.T) {
		got := CrashSpikeMessage("ViewController.swift", "closure #1 in load()", "Fatal error")
		want := "ViewController.swift: closure #1 in load() - Fatal error"
		if got != want {
			t.Errorf("CrashSpikeMessage = %q, want %q", got, want)
		}
	})

	t.Run("keeps an Objective-C selector as it is", func(t *testing.T) {
		got := CrashSpikeMessage("Detail.m", "-[Detail viewDidLoad]", "unrecognized selector")
		want := "Detail.m: -[Detail viewDidLoad] - unrecognized selector"
		if got != want {
			t.Errorf("CrashSpikeMessage = %q, want %q", got, want)
		}
	})
}

func TestAnrSpikeMessage(t *testing.T) {
	got := AnrSpikeMessage("Bar.kt", "run", "Input dispatching timed out")
	want := "Bar.kt: run() - Input dispatching timed out"
	if got != want {
		t.Errorf("AnrSpikeMessage = %q, want %q", got, want)
	}
}

func TestBugReportMessage(t *testing.T) {
	t.Run("carries the description through unchanged", func(t *testing.T) {
		got := BugReportMessage("Login button <b>does nothing</b>", "")
		want := "Login button <b>does nothing</b>"
		if got != want {
			t.Errorf("BugReportMessage = %q, want %q", got, want)
		}
	})

	t.Run("replaces an empty description with a placeholder", func(t *testing.T) {
		got := BugReportMessage("", "")
		want := "No description provided."
		if got != want {
			t.Errorf("BugReportMessage = %q, want %q", got, want)
		}
	})

	t.Run("appends the user id after the description", func(t *testing.T) {
		got := BugReportMessage("Login button does nothing", "user-123")
		want := "Login button does nothing\n\nReported by User ID: user-123"
		if got != want {
			t.Errorf("BugReportMessage = %q, want %q", got, want)
		}
	})

	t.Run("appends the user id after the placeholder", func(t *testing.T) {
		got := BugReportMessage("", "user-123")
		want := "No description provided.\n\nReported by User ID: user-123"
		if got != want {
			t.Errorf("BugReportMessage = %q, want %q", got, want)
		}
	})
}

func TestBugReportTitle(t *testing.T) {
	t.Run("names the user id after the title", func(t *testing.T) {
		got := BugReportTitle("MyApp", "user-123")
		want := "MyApp - New Bug Report from User ID: user-123"
		if got != want {
			t.Errorf("BugReportTitle = %q, want %q", got, want)
		}
	})

	t.Run("leaves out the user id when there is none", func(t *testing.T) {
		got := BugReportTitle("MyApp", "")
		want := "MyApp - New Bug Report"
		if got != want {
			t.Errorf("BugReportTitle = %q, want %q", got, want)
		}
	})
}

func TestErrorGroupURL(t *testing.T) {
	got := ErrorGroupURL("https://measure.sh", "team-1", "app-1", "fp-1")
	want := "https://measure.sh/team-1/errors/app-1/fp-1"
	if got != want {
		t.Errorf("ErrorGroupURL = %q, want %q", got, want)
	}
}

func TestAppHangSpikeMessage(t *testing.T) {
	t.Run("adds parentheses to a bare method name", func(t *testing.T) {
		if got, want := AppHangSpikeMessage("ViewController.swift", "load"), "ViewController.swift: load()"; got != want {
			t.Errorf("AppHangSpikeMessage = %q, want %q", got, want)
		}
	})

	t.Run("keeps a Swift signature and an Objective-C selector as they are", func(t *testing.T) {
		if got, want := AppHangSpikeMessage("ViewController.swift", "closure #1 in load()"), "ViewController.swift: closure #1 in load()"; got != want {
			t.Errorf("AppHangSpikeMessage = %q, want %q", got, want)
		}
		if got, want := AppHangSpikeMessage("Detail.m", "-[Detail viewDidLoad]"), "Detail.m: -[Detail viewDidLoad]"; got != want {
			t.Errorf("AppHangSpikeMessage = %q, want %q", got, want)
		}
	})
}

func TestBugReportURL(t *testing.T) {
	got := BugReportURL("https://measure.sh", "team-1", "app-1", "bug-1")
	want := "https://measure.sh/team-1/bug_reports/app-1/bug-1"
	if got != want {
		t.Errorf("BugReportURL = %q, want %q", got, want)
	}
}
