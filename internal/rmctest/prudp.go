package rmctest

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"net"
	"reflect"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/constants"
	"github.com/PretendoNetwork/nex-go/v2/types"
)

// PRUDPPacket implements nex.PacketInterface with a real *nex.PRUDPConnection sender.
type PRUDPPacket struct {
	sender  *nex.PRUDPConnection
	message *nex.RMCMessage
	payload []byte
}

func (p *PRUDPPacket) Sender() nex.ConnectionInterface { return p.sender }
func (p *PRUDPPacket) Payload() []byte                 { return p.payload }
func (p *PRUDPPacket) SetPayload(payload []byte)       { p.payload = payload }
func (p *PRUDPPacket) RMCMessage() *nex.RMCMessage     { return p.message }
func (p *PRUDPPacket) SetRMCMessage(m *nex.RMCMessage) { p.message = m }

// NewPRUDPEndPoint creates a PRUDPEndPoint bound to a fresh PRUDPServer.
func NewPRUDPEndPoint() *nex.PRUDPEndPoint {
	server := nex.NewPRUDPServer()
	endpoint := nex.NewPRUDPEndPoint(1)
	server.BindPRUDPEndPoint(endpoint)
	return endpoint
}

// AttachPRUDPConnection creates a connected *nex.PRUDPConnection attached to endpoint
// and registered in endpoint.Connections so FindConnectionByPID and FindConnectionByID work.
func AttachPRUDPConnection(endpoint *nex.PRUDPEndPoint, pid uint64, connID uint32, ip string, port int) *nex.PRUDPConnection {
	addr := &net.UDPAddr{IP: net.ParseIP(ip), Port: port}
	sock := nex.NewSocketConnection(endpoint.Server, addr, nil)
	conn := nex.NewPRUDPConnection(sock)
	conn.ID = connID
	conn.SetPID(types.NewPID(pid))
	conn.ConnectionState = nex.StateConnected
	conn.DefaultPRUDPVersion = 1
	conn.StreamType = constants.StreamTypeRVSecure
	conn.StreamID = endpoint.StreamID
	conn.StreamSettings = endpoint.DefaultStreamSettings.Copy()

	field := reflect.ValueOf(conn).Elem().FieldByName("endpoint")
	*(*(*nex.PRUDPEndPoint))(unsafe.Pointer(field.UnsafeAddr())) = endpoint

	key := fmt.Sprintf("%s-%d-%d-%d", addr.String(), conn.StreamType, conn.StreamID, connID)
	endpoint.Connections.Set(key, conn)
	return conn
}

// NewPRUDPPacket wraps conn in a PacketInterface.
func NewPRUDPPacket(conn *nex.PRUDPConnection) *PRUDPPacket {
	return &PRUDPPacket{sender: conn}
}

// SQLHandler handles mocked SQL queries/execs in unit tests.
type SQLHandler struct {
	mu      sync.Mutex
	Queries []string
	OnQuery func(query string, args []driver.NamedValue) (cols []string, rows [][]driver.Value, err error)
	OnExec  func(query string, args []driver.NamedValue) (driver.Result, error)
}

func (h *SQLHandler) record(q string) {
	h.mu.Lock()
	h.Queries = append(h.Queries, q)
	h.mu.Unlock()
}

var mockDriverSeq atomic.Int64

// OpenMockDB returns a *sql.DB backed by handler.
func OpenMockDB(handler *SQLHandler) *sql.DB {
	name := fmt.Sprintf("rmctest_mock_%d", mockDriverSeq.Add(1))
	sql.Register(name, &mockDriver{handler: handler})
	db, err := sql.Open(name, "")
	if err != nil {
		panic(err)
	}
	return db
}

type mockDriver struct{ handler *SQLHandler }

func (d *mockDriver) Open(string) (driver.Conn, error) { return &mockConn{handler: d.handler}, nil }

type mockConn struct{ handler *SQLHandler }

func (c *mockConn) Prepare(string) (driver.Stmt, error) { return nil, fmt.Errorf("not implemented") }
func (c *mockConn) Close() error                        { return nil }
func (c *mockConn) Begin() (driver.Tx, error)           { return nil, fmt.Errorf("not implemented") }

func (c *mockConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.handler.record(query)
	if c.handler.OnQuery == nil {
		return &mockRows{}, nil
	}
	cols, rows, err := c.handler.OnQuery(query, args)
	if err != nil {
		return nil, err
	}
	return &mockRows{cols: cols, rows: rows}, nil
}

func (c *mockConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.handler.record(query)
	if c.handler.OnExec == nil {
		return driver.RowsAffected(1), nil
	}
	return c.handler.OnExec(query, args)
}

type mockRows struct {
	cols []string
	rows [][]driver.Value
	idx  int
}

func (r *mockRows) Columns() []string { return r.cols }
func (r *mockRows) Close() error      { return nil }
func (r *mockRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.idx])
	r.idx++
	return nil
}
