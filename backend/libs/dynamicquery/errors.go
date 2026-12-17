package dynamicquery

// The error types of the error_type column.
const (
	ErrorTypeCrash          = "Crash"
	ErrorTypeANR            = "ANR"
	ErrorTypeHandledError   = "Handled Error"
	ErrorTypeUnhandledError = "Unhandled Error"
	ErrorTypeAppHang        = "App Hang"
)

// The app hang states of the app_hang_state column.
const (
	AppHangStateKilled    = "Killed"
	AppHangStateRecovered = "Recovered"
)

// Rows written before the severity column existed have it empty; there
// handled=false means the app died. So an unhandled non-fatal error only
// matches rows that name their severity.
const (
	CrashSQL          = "(type = 'exception' and (`exception.severity` = 'fatal' or (`exception.severity` = '' and `exception.handled` = false)))"
	HandledErrorSQL   = "(type = 'exception' and (`exception.severity` = 'handled' or (`exception.severity` = '' and `exception.handled` = true)))"
	UnhandledErrorSQL = "(type = 'exception' and `exception.severity` = 'unhandled')"
	ANRSQL            = "(type = 'anr')"
	AppHangSQL        = "(type = 'app_hang')"
)

// ErrorTypes lists the error types in the order that a list of them shows.
var ErrorTypes = []string{ErrorTypeCrash, ErrorTypeANR, ErrorTypeHandledError, ErrorTypeUnhandledError, ErrorTypeAppHang}

// ErrorTypePredicates is the condition on the events table for each error
// type.
var ErrorTypePredicates = map[string]string{
	ErrorTypeCrash:          CrashSQL,
	ErrorTypeANR:            ANRSQL,
	ErrorTypeHandledError:   HandledErrorSQL,
	ErrorTypeUnhandledError: UnhandledErrorSQL,
	ErrorTypeAppHang:        AppHangSQL,
}
