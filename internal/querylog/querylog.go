// Package querylog provides asynchronous, non-blocking logging for database query operations.
// Logs are written to disk in JSON lines format, with one log entry per line.
// The package uses a background worker goroutine to prevent slow disk I/O from blocking
// request handlers.
package querylog

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
)

var (
	// globalMu protects access to the global queryLogger singleton.
	// This ensures thread-safe registration and use of the application logger.
	globalMu    sync.RWMutex
	queryLogger *QueryLogger
)

// SetLogger registers the application query logger used by the package-level
// LogQuery helper so other packages share the single logger instance.
// Call this once during application initialization.
func SetLogger(logger *QueryLogger) {
	globalMu.Lock()
	queryLogger = logger
	globalMu.Unlock()
}

// LogQuery records a query operation with the registered application query logger.
// It is a no-op when no logger has been registered.
// Use operation labels like "TableName.MethodName" or "repository/package/operation".
// Optionally include the SQL query text for debugging and analysis.
//
// Example usage:
//
//	start := time.Now()
//	err := db.Find(&users).Error
//	querylog.LogQuery("User.FindAll", time.Since(start), err, "", "")
func LogQuery(operation string, duration time.Duration, err error, requestID string, queryText string) {
	globalMu.RLock()
	logger := queryLogger
	defer globalMu.RUnlock()
	if logger == nil {
		return
	}
	logger.LogQuery(operation, duration, err, requestID, queryText)
}

// IsRecordNotFound reports whether err represents a missing row rather than an
// operational database failure. A missing row is an expected repository outcome
// and must not be logged as a query error.
func IsRecordNotFound(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "record not found")
}

// QueryLog holds information about a database query operation.
// Instead of capturing raw SQL query text (which is complex with both GORM and raw SQL),
// we use an Operation label to identify where in the codebase the query came from.
// This allows us to track performance by repository method/function.
type QueryLog struct {
	// Timestamp records when the query was executed.
	Timestamp time.Time `json:"timestamp"`

	// Operation is a descriptive label identifying the repository method/operation,
	// e.g., "AudienceProfile.ByID" or "Campaign.SelectByFilter".
	// Format: "RepositoryName.MethodName" or "package/Entity.Operation"
	Operation string `json:"operation"`

	// DurationMS is how long the query took to execute, in milliseconds.
	DurationMS int64 `json:"duration_ms"`

	// Error contains the error message if the query failed, or is empty if successful.
	Error string `json:"error,omitempty"`

	// RequestID is an optional correlation ID to link this log to an HTTP request.
	// Can be an empty string if request correlation is not needed.
	RequestID string `json:"request_id,omitempty"`

	// QueryText is the optional SQL query text (raw SQL or GORM-generated).
	// This is populated from either raw SQL queries or GORM's Statement.SQL.
	// Empty if not provided.
	QueryText string `json:"query_text,omitempty"`

	// Service is the name of the service that created this log (e.g., "yamata").
	Service string `json:"service"`
}

// QueryLogger handles asynchronous, non-blocking logging of database query operations.
// It uses a buffered channel to queue logs and a background worker goroutine to
// write them to disk, preventing slow I/O from blocking request handlers.
type QueryLogger struct {
	// logChan is a buffered "mailbox" channel where operations are queued.
	// The large buffer (50,000 items) absorbs spikes in query volume.
	logChan chan QueryLog

	// file is the open file handle where logs are persisted.
	file *os.File

	// writer is a buffered writer wrapper around the file.
	// Buffering reduces the number of system calls and improves throughput.
	writer *bufio.Writer

	// lifecycle serializes closing the channel with active senders.
	lifecycle sync.RWMutex
	closed    bool
	closeErr  error

	// wg is a wait group used to synchronize shutdown with the worker goroutine.
	wg sync.WaitGroup

	// dropped is an atomic counter tracking how many logs were dropped
	// because the channel buffer was full.
	dropped int64
}

// NewQueryLogger creates and starts a new async query logger.
// All database operations logged via this instance will be written to filePath asynchronously.
// The logger uses a 50,000-item buffer to prevent request handlers from blocking on disk I/O.
//
// Parameters:
//
//	filePath: Where to write the JSON lines log file (e.g., "./queries.jsonl")
//
// Returns:
//
//	*QueryLogger: A configured and running logger instance, or error if file cannot be opened.
//
// Example:
//
//	logger, err := NewQueryLogger("./queries.jsonl")
//	if err != nil {
//	  log.Fatalf("Failed to create query logger: %v", err)
//	}
//	defer logger.Close()
//
// This only kept for backwards compatibility
func NewQueryLogger(filePath string) (*QueryLogger, error) {
	// Open (or create) the log file in append mode.
	// os.O_CREATE: Create the file if it doesn't exist
	// os.O_APPEND: Always write at the end of the file (safe for concurrent appends)
	// os.O_WRONLY: Write-only mode (we don't read from this file)
	// 0644: File permissions (rw-r--r--)
	file, err := os.OpenFile(filePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil, err
	}

	ql := &QueryLogger{
		logChan: make(chan QueryLog, 50000), // Large buffer to absorb bursts of queries
		file:    file,
		writer:  bufio.NewWriter(file), // Buffered writer groups writes together (faster)
	}

	// Launch the background worker goroutine that writes queued logs to disk.
	// This runs independently and won't block request handlers.
	ql.wg.Add(1)
	go ql.worker()

	return ql, nil
}

// worker is the background goroutine that handles all disk I/O for query logs.
// It runs independently and won't block request handlers.
// It writes logs as JSON lines (one log per line) to the output file.
func (ql *QueryLogger) worker() {
	defer ql.wg.Done()

	// Periodic flush timer: even if logs come in slowly, we still write them
	// to disk every 500ms to avoid stale data sitting in the buffer.
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		// Case 1: New log entry received from the channel
		case log, ok := <-ql.logChan:
			if !ok {
				// Channel is closed, which means LogQuery is no longer being called.
				// Flush any remaining buffered data and exit the worker.
				ql.writer.Flush()
				return
			}

			// Serialize the log entry to JSON format.
			jsonData, err := json.Marshal(log)
			if err != nil {
				// If JSON encoding fails (shouldn't happen), skip this log.
				continue
			}

			// Write the JSON data followed by a newline.
			// The writer is buffered, so this doesn't trigger immediate disk I/O.
			ql.writer.Write(jsonData)
			ql.writer.WriteString("\n")

		// Case 2: Periodic flush timeout
		case <-ticker.C:
			// Every 500ms, flush the buffered writer to disk.
			// This ensures logs don't sit in memory for too long.
			ql.writer.Flush()
		}
	}
}

// LogQuery records a database operation with its execution time, errors, and optional query text.
// This method is called from repository methods to track query performance.
//
// Parameters:
//   - operation: A descriptive label identifying where the query came from,
//     e.g., "AudienceProfile.ByID" or "Campaign.SelectByFilter".
//     Format: "RepositoryName.MethodName" or "package/Entity.Operation"
//   - duration: How long the query/operation took to execute
//   - err: Any error that occurred during execution (nil if successful)
//   - requestID: Optional correlation ID to link logs to HTTP requests (can be empty string)
//   - queryText: Optional SQL query text. For GORM queries, extract with r.db.Statement.SQL.String().
//     For raw SQL, pass the query template string. Leave empty if not needed.
//
// Performance:
//   - Logging operation label: <1 microsecond
//   - Reading GORM SQL: <1 microsecond
//   - No callback overhead; query text is read AFTER execution
//
// Examples:
//
//	GORM query with SQL extraction:
//	  start := time.Now()
//	  err := r.db.Where("id = ?", id).Last(&profile).Error
//	  queryLogger.LogQuery("AudienceProfile.ByID", time.Since(start), err, "", r.db.Statement.SQL.String())
//
//	Raw SQL with query template:
//	  start := time.Now()
//	  query := "SELECT * FROM users WHERE id = ? AND status = ?"
//	  err := r.db.WithContext(ctx).Raw(query, id, status).Scan(&users).Error
//	  queryLogger.LogQuery("User.FindByIdAndStatus", time.Since(start), err, "", query)
func (ql *QueryLogger) LogQuery(
	operation string,
	duration time.Duration,
	err error,
	requestID string,
	queryText string,
) {
	// A missing row is a normal lookup outcome, so it is logged (if at all) as a
	// successful query rather than as an error.
	if IsRecordNotFound(err) {
		err = nil
	}

	// Only log slow queries (> 10ms) or errors to reduce I/O overhead.
	// Adjust this threshold based on your performance requirements.
	// Fast successful queries (< 10ms, no errors) are ignored to save memory and I/O.
	if duration < 10*time.Millisecond && err == nil {
		return // Don't log fast, successful queries - saves memory and I/O
	}

	// Build the query log entry with all relevant information.
	log := QueryLog{
		Timestamp:  time.Now(),
		Operation:  operation, // The operation label (required)
		DurationMS: duration.Milliseconds(),
		RequestID:  requestID,
		QueryText:  queryText, // SQL query (optional)
		Service:    "yamata",  // Your service name
	}

	// If there was an error, convert it to a string for logging.
	// This makes it easier to search and analyze error patterns.
	if err != nil {
		log.Error = err.Error()
	}

	// Send the log to the worker goroutine's channel (non-blocking send).
	// If the channel buffer is full, we drop the log to avoid blocking
	// the main request handler (the caller of this function).
	ql.lifecycle.RLock()
	defer ql.lifecycle.RUnlock()
	if ql.closed {
		return
	}
	select {
	case ql.logChan <- log:
		// Log successfully queued for writing
	default:
		// Channel buffer is full; drop this log and increment counter.
		// This prevents slow disk I/O from blocking request handling.
		// Monitor dropped count with GetDroppedCount() - if it's high, increase buffer size.
		atomic.AddInt64(&ql.dropped, 1)
	}
}

// Close gracefully shuts down the logger and flushes all pending logs to disk.
// This should be called during application shutdown (e.g., in a defer in main()).
// It waits for the background worker to finish writing all queued logs before returning.
//
// Example:
//
//	logger, _ := NewQueryLogger("./queries.jsonl")
//	defer logger.Close()  // Ensure all logs are written before process exits
func (ql *QueryLogger) Close() error {
	// Signal the worker goroutine to stop accepting new logs and flush remaining data.
	ql.lifecycle.Lock()
	defer ql.lifecycle.Unlock()
	if ql.closed {
		return ql.closeErr
	}
	ql.closed = true
	close(ql.logChan)

	// Block until the worker goroutine finishes (all logs written and file flushed).
	ql.wg.Wait()

	// Close the underlying file handle.
	ql.closeErr = errors.Join(ql.writer.Flush(), ql.file.Close())
	return ql.closeErr
}

// GetDroppedCount returns the number of log entries that were dropped due to
// the channel buffer being full. High dropped counts indicate the buffer is too
// small for your query volume and should be increased in NewQueryLogger.
//
// Returns:
//
//	The count of dropped logs since the logger was created.
//
// Example:
//
//	if logger.GetDroppedCount() > 0 {
//	  log.Printf("Warning: %d query logs were dropped", logger.GetDroppedCount())
//	}
func (ql *QueryLogger) GetDroppedCount() int64 {
	return atomic.LoadInt64(&ql.dropped)
}
