package filter

import (
	"fmt"
	"time"

	"backend/libs/devicememory"
	"backend/libs/dynamicquery"
	"backend/libs/symbol"
)

// Entity is one subject a filter can be written against, such as builds,
// events or spans.
type Entity struct {
	dynamicquery.Source

	// Name is what a request specifies to filter this subject.
	Name string

	// Keys is everything this subject can be filtered by.
	Keys []Key

	// MaxTimeBucketWidth is the widest time bucket used by any of the entity's
	// tables. Bucketed queries may include rows from this bucket past the range
	// end, so custom key bindings must be resolved that far past it. Zero means
	// all tables store raw timestamps.
	MaxTimeBucketWidth time.Duration
}

func FindByName(name string) (Entity, error) {
	switch name {
	case BuildsEntity.Name:
		return BuildsEntity, nil
	case SpansEntity.Name:
		return SpansEntity, nil
	case BugReportsEntity.Name:
		return BugReportsEntity, nil
	case JourneysEntity.Name:
		return JourneysEntity, nil
	case FunnelsEntity.Name:
		return FunnelsEntity, nil
	case AlertsEntity.Name:
		return AlertsEntity, nil
	case NetworkEntity.Name:
		return NetworkEntity, nil
	case SessionsEntity.Name:
		return SessionsEntity, nil
	case ErrorsEntity.Name:
		return ErrorsEntity, nil
	case ErrorGroupEventsEntity.Name:
		return ErrorGroupEventsEntity, nil
	case AppHealthEntity.Name:
		return AppHealthEntity, nil
	case MemoryEntity.Name:
		return MemoryEntity, nil
	case ProfilesEntity.Name:
		return ProfilesEntity, nil
	case DevicesEntity.Name:
		return DevicesEntity, nil
	case DashboardsEntity.Name:
		return DashboardsEntity, nil
	}

	return Entity{}, fmt.Errorf("Unknown filter entity %q", name)
}

const (
	KeyGroupError     KeyGroup = "Error"
	KeyGroupAppHang   KeyGroup = "App Hang"
	KeyGroupVersion   KeyGroup = "Version"
	KeyGroupBuild     KeyGroup = "Build"
	KeyGroupSpan      KeyGroup = "Span"
	KeyGroupRequest   KeyGroup = "Request"
	KeyGroupBugReport KeyGroup = "Bug Report"
	KeyGroupSession   KeyGroup = "Session"
	KeyGroupMemory    KeyGroup = "Memory"
	KeyGroupProfile   KeyGroup = "Profile"
	KeyGroupUser      KeyGroup = "User"
	KeyGroupOS        KeyGroup = "OS"
	KeyGroupDevice    KeyGroup = "Device"
	KeyGroupNetwork   KeyGroup = "Network"
	KeyGroupLocation  KeyGroup = "Location"
	KeyGroupCustom    KeyGroup = "Custom Attributes"
)

// keyGroupOrder is the order the filter bar shows groups in.
var keyGroupOrder = []KeyGroup{
	KeyGroupError, KeyGroupBugReport, KeyGroupSession, KeyGroupMemory, KeyGroupProfile, KeyGroupSpan, KeyGroupRequest, KeyGroupBuild,
	KeyGroupVersion, KeyGroupUser, KeyGroupOS, KeyGroupDevice, KeyGroupNetwork, KeyGroupLocation,
	KeyGroupCustom, KeyGroupAppHang,
}

func ListKeyGroups(keys []Key) []KeyGroup {
	present := make(map[KeyGroup]bool, len(keys))
	for _, key := range keys {
		present[key.KeyGroup] = true
	}

	keyGroups := []KeyGroup{}
	for _, keyGroup := range keyGroupOrder {
		if present[keyGroup] {
			keyGroups = append(keyGroups, keyGroup)
		}
	}
	return keyGroups
}

// The keys an entity can be filtered by. A key is defined once here and
// shared by every entity that has it, so an app version is called the same
// thing, described the same way and offers the same operators everywhere. A
// definition says what a key is; how it maps to data is the entity's binding.
var (
	versionName = Key{
		Field: dynamicquery.Field{
			Name:      "version_name",
			ValueType: dynamicquery.ValueTypeString,
			Operators: []dynamicquery.Operator{
				dynamicquery.OperatorIn, dynamicquery.OperatorNotIn,
				dynamicquery.OperatorContains, dynamicquery.OperatorStartsWith,
			},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "App version",
		Description: "The version of the app.",
		KeyGroup:    KeyGroupVersion,
	}

	versionCode = Key{
		Field: dynamicquery.Field{
			Name:                "version_code",
			ValueType:           dynamicquery.ValueTypeString,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Build number",
		Description: "The build number (Version Code on Android, Bundle Version on iOS).",
		KeyGroup:    KeyGroupVersion,
	}

	patchVersion = Key{
		Field: dynamicquery.Field{
			Name:      "patch_version",
			ValueType: dynamicquery.ValueTypeString,
			Operators: []dynamicquery.Operator{
				dynamicquery.OperatorIn, dynamicquery.OperatorNotIn, dynamicquery.OperatorContains,
			},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Patch version",
		Description: "The version of an Over-The-Air patch.",
		KeyGroup:    KeyGroupVersion,
	}

	patchID = Key{
		Field: dynamicquery.Field{
			Name:      "patch_id",
			ValueType: dynamicquery.ValueTypeUUID,
			Operators: []dynamicquery.Operator{
				dynamicquery.OperatorIn, dynamicquery.OperatorNotIn,
				dynamicquery.OperatorIsSet, dynamicquery.OperatorIsNotSet,
			},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Patch id",
		Description: "The id of an Over-The-Air patch.",
		KeyGroup:    KeyGroupVersion,
	}

	mappingType = Key{
		Field: dynamicquery.Field{
			Name:                "mapping_type",
			ValueType:           dynamicquery.ValueTypeEnum,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList,
			EnumValues:          mappingTypes(),
		},
		Label:       "Mapping type",
		Description: "The kind of symbol file uploaded: proguard, dSYM, ELF debug or JS bundle.",
		KeyGroup:    KeyGroupBuild,
	}

	spanStatus = Key{
		Field: dynamicquery.Field{
			Name:                "span_status",
			ValueType:           dynamicquery.ValueTypeEnum,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList,
			EnumValues:          []string{"unset", "ok", "error"},
		},
		Label:       "Span status",
		Description: "Status of the span.",
		KeyGroup:    KeyGroupSpan,
	}

	httpMethod = Key{
		Field: dynamicquery.Field{
			Name:                "http_method",
			ValueType:           dynamicquery.ValueTypeEnum,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList,
			EnumValues:          []string{"get", "post", "put", "patch", "delete"},
		},
		Label:       "HTTP method",
		Description: "The HTTP method of the request.",
		KeyGroup:    KeyGroupRequest,
	}

	bugReportStatus = Key{
		Field: dynamicquery.Field{
			Name:                "bug_report_status",
			ValueType:           dynamicquery.ValueTypeEnum,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList,
			EnumValues:          []string{"open", "closed"},
		},
		Label:       "Status",
		Description: "Whether the bug report is open or closed.",
		KeyGroup:    KeyGroupBugReport,
	}

	errorType = Key{
		Field: dynamicquery.Field{
			Name:                "error_type",
			ValueType:           dynamicquery.ValueTypeEnum,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList,
			EnumValues:          dynamicquery.ErrorTypes,
		},
		Label:       "Error Type",
		Description: "Crash, ANR, handled error, unhandled error or app hang.",
		KeyGroup:    KeyGroupError,
	}

	memoryError = Key{
		Field: dynamicquery.Field{
			Name:                "memory_error",
			ValueType:           dynamicquery.ValueTypeBool,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorEq},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList,
			EnumValues:          []string{"true", "false"},
		},
		Label:       "Memory error",
		Description: "Whether the error is a native Android memory error caught by GWP-ASan or MTE.",
		KeyGroup:    KeyGroupError,
	}

	sessionEvents = Key{
		Field: dynamicquery.Field{
			Name:                "session_events",
			ValueType:           dynamicquery.ValueTypeEnum,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList,
			EnumValues: []string{
				"fatal_error", "unhandled_error", "handled_error",
				"anr", "recovered_app_hang", "killed_app_hang",
				"bug_report", "user_interaction",
			},
		},
		Label:       "Events",
		Description: "The kinds of events contained in the session.",
		KeyGroup:    KeyGroupSession,
	}

	sessionCustomEvent = Key{
		Field: dynamicquery.Field{
			Name:      "session_custom_event",
			ValueType: dynamicquery.ValueTypeString,
			Operators: []dynamicquery.Operator{
				dynamicquery.OperatorIn, dynamicquery.OperatorNotIn,
				dynamicquery.OperatorContains, dynamicquery.OperatorStartsWith,
			},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Custom event name",
		Description: "The name of a custom event tracked in the session.",
		KeyGroup:    KeyGroupSession,
	}

	sessionLog = Key{
		Field: dynamicquery.Field{
			Name:      "session_log",
			ValueType: dynamicquery.ValueTypeString,
			Operators: []dynamicquery.Operator{
				dynamicquery.OperatorContains, dynamicquery.OperatorNotContains,
				dynamicquery.OperatorStartsWith, dynamicquery.OperatorEndsWith,
			},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeNone,
		},
		Label:       "Log",
		Description: "Text of a log message.",
		KeyGroup:    KeyGroupSession,
	}

	sessionErrorText = Key{
		Field: dynamicquery.Field{
			Name:      "session_error_text",
			ValueType: dynamicquery.ValueTypeString,
			Operators: []dynamicquery.Operator{
				dynamicquery.OperatorContains, dynamicquery.OperatorNotContains,
				dynamicquery.OperatorStartsWith, dynamicquery.OperatorEndsWith,
			},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeNone,
		},
		Label:       "Error text",
		Description: "Text from a crash, ANR or error - name, message, error code, location (source file, class or method)",
		KeyGroup:    KeyGroupSession,
	}

	sessionScreen = Key{
		Field: dynamicquery.Field{
			Name:      "session_screen",
			ValueType: dynamicquery.ValueTypeString,
			Operators: []dynamicquery.Operator{
				dynamicquery.OperatorIn, dynamicquery.OperatorNotIn,
				dynamicquery.OperatorContains, dynamicquery.OperatorStartsWith,
			},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Screen",
		Description: "A screen shown in the session: a screen view name, or an activity, fragment or view controller class name.",
		KeyGroup:    KeyGroupSession,
	}

	sessionForegroundBackground = Key{
		Field: dynamicquery.Field{
			Name:                "session_foreground_background",
			ValueType:           dynamicquery.ValueTypeEnum,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList,
			EnumValues:          []string{"foreground", "background"},
		},
		Label:       "Foreground/Background",
		Description: "Whether the session ran in the foreground, background, or both.",
		KeyGroup:    KeyGroupSession,
	}

	sessionDurationMinutes = Key{
		Field: dynamicquery.Field{
			Name:      "session_duration_minutes",
			ValueType: dynamicquery.ValueTypeUInt32,
			Operators: []dynamicquery.Operator{
				dynamicquery.OperatorGt, dynamicquery.OperatorGte, dynamicquery.OperatorLt, dynamicquery.OperatorLte,
			},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeNone,
		},
		Label:       "Duration (minutes)",
		Description: "The time from the first event to the last event of the session, in minutes.",
		KeyGroup:    KeyGroupSession,
	}

	appState = Key{
		Field: dynamicquery.Field{
			Name:                "app_state",
			ValueType:           dynamicquery.ValueTypeEnum,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorEq},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList,
			EnumValues:          []string{"foreground", "user_service", "background"},
		},
		Label:       "App state",
		Description: "Whether the app was in the foreground, running a user-perceived service, or in the background. Android only, ignored for iOS.",
		KeyGroup:    KeyGroupMemory,
	}

	appHangState = Key{
		Field: dynamicquery.Field{
			Name:                "app_hang_state",
			ValueType:           dynamicquery.ValueTypeEnum,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList,
			EnumValues:          []string{AppHangStateKilled, AppHangStateRecovered},
		},
		Label:       "State",
		Description: "Whether the app was killed during the hang or recovered from it.",
		KeyGroup:    KeyGroupAppHang,
	}

	profileTrigger = Key{
		Field: dynamicquery.Field{
			Name:                "profile_trigger",
			ValueType:           dynamicquery.ValueTypeString,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Profile trigger",
		Description: "The Android profiling trigger (Android 16 and above), such as an ANR or app fully drawn.",
		KeyGroup:    KeyGroupProfile,
	}

	deviceTotalMemory = Key{
		Field: dynamicquery.Field{
			Name:                "device_total_memory",
			ValueType:           dynamicquery.ValueTypeEnum,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList,
			EnumValues:          devicememory.Names(),
		},
		Label:       "Device total memory",
		Description: "The total memory of the device.",
		KeyGroup:    KeyGroupDevice,
	}

	userID = Key{
		Field: dynamicquery.Field{
			Name:      "user_id",
			ValueType: dynamicquery.ValueTypeString,
			Operators: []dynamicquery.Operator{
				dynamicquery.OperatorIn, dynamicquery.OperatorNotIn,
				dynamicquery.OperatorContains, dynamicquery.OperatorStartsWith,
			},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "User ID",
		Description: "The user id of the session.",
		KeyGroup:    KeyGroupUser,
	}

	bugReportDescription = Key{
		Field: dynamicquery.Field{
			Name:      "bug_report_description",
			ValueType: dynamicquery.ValueTypeString,
			Operators: []dynamicquery.Operator{
				dynamicquery.OperatorContains, dynamicquery.OperatorNotContains,
				dynamicquery.OperatorStartsWith, dynamicquery.OperatorEndsWith,
			},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeNone,
		},
		Label:       "Description",
		Description: "The bug report description written by the reporter.",
		KeyGroup:    KeyGroupBugReport,
	}

	sessionID = Key{
		Field: dynamicquery.Field{
			Name:                "session_id",
			ValueType:           dynamicquery.ValueTypeUUID,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeNone,
		},
		Label:       "Session ID",
		Description: "The id of the session.",
		KeyGroup:    KeyGroupSession,
	}

	osName = Key{
		Field: dynamicquery.Field{
			Name:                "os_name",
			ValueType:           dynamicquery.ValueTypeString,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "OS name",
		Description: "The name of the operating system.",
		KeyGroup:    KeyGroupOS,
	}

	osVersion = Key{
		Field: dynamicquery.Field{
			Name:      "os_version",
			ValueType: dynamicquery.ValueTypeString,
			Operators: []dynamicquery.Operator{
				dynamicquery.OperatorIn, dynamicquery.OperatorNotIn,
				dynamicquery.OperatorContains, dynamicquery.OperatorStartsWith,
			},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "OS version",
		Description: "The version of the operating system.",
		KeyGroup:    KeyGroupOS,
	}

	deviceName = Key{
		Field: dynamicquery.Field{
			Name:      "device_name",
			ValueType: dynamicquery.ValueTypeString,
			Operators: []dynamicquery.Operator{
				dynamicquery.OperatorIn, dynamicquery.OperatorNotIn,
				dynamicquery.OperatorContains, dynamicquery.OperatorStartsWith,
			},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Device name",
		Description: "The name of the device.",
		KeyGroup:    KeyGroupDevice,
	}

	deviceModel = Key{
		Field: dynamicquery.Field{
			Name:      "device_model",
			ValueType: dynamicquery.ValueTypeString,
			Operators: []dynamicquery.Operator{
				dynamicquery.OperatorIn, dynamicquery.OperatorNotIn,
				dynamicquery.OperatorContains, dynamicquery.OperatorStartsWith,
			},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Device model",
		Description: "The model of the device, such as Pixel 8 or iPhone 15.",
		KeyGroup:    KeyGroupDevice,
	}

	deviceManufacturer = Key{
		Field: dynamicquery.Field{
			Name:                "device_manufacturer",
			ValueType:           dynamicquery.ValueTypeString,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Device manufacturer",
		Description: "The manufacturer of the device.",
		KeyGroup:    KeyGroupDevice,
	}

	locale = Key{
		Field: dynamicquery.Field{
			Name:                "locale",
			ValueType:           dynamicquery.ValueTypeString,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Locale",
		Description: "The device locale.",
		KeyGroup:    KeyGroupDevice,
	}

	networkType = Key{
		Field: dynamicquery.Field{
			Name:                "network_type",
			ValueType:           dynamicquery.ValueTypeString,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Network type",
		Description: "The kind of network connection: wifi, cellular and so on.",
		KeyGroup:    KeyGroupNetwork,
	}

	networkGeneration = Key{
		Field: dynamicquery.Field{
			Name:                "network_generation",
			ValueType:           dynamicquery.ValueTypeString,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Network generation",
		Description: "The cellular network generation: 2g, 3g, 4g and so on.",
		KeyGroup:    KeyGroupNetwork,
	}

	networkProvider = Key{
		Field: dynamicquery.Field{
			Name:                "network_provider",
			ValueType:           dynamicquery.ValueTypeString,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Network provider",
		Description: "The name of the network service provider.",
		KeyGroup:    KeyGroupNetwork,
	}

	country = Key{
		Field: dynamicquery.Field{
			Name:                "country",
			ValueType:           dynamicquery.ValueTypeString,
			Operators:           []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn},
			ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample,
		},
		Label:       "Country",
		Description: "The country the device was in, as a country code.",
		KeyGroup:    KeyGroupLocation,
	}
)

func mappingTypes() []string {
	types := symbol.MappingTypes()
	names := make([]string, len(types))
	for i, mappingType := range types {
		names[i] = mappingType.String()
	}
	return names
}
