package perf

import (
	"context"
	"fmt"
	"io"

	"github.com/tarantool/go-tarantool/v3"
)

// fetchChunkSize is the number of bytes requested per eval.
const fetchChunkSize = 1 << 20

// sizeLuaScript returns the profile file size. Used before fetchProfile
// for an early "no profile file" error and a post-fetch integrity check.
const sizeLuaScript = `
	local fio = require('fio')
	local args = ...
	local st = fio.stat(args.path)
	if st == nil then return nil, 'no profile file: ' .. tostring(args.path) end
	return st.size
`

// fetchLuaScript reads one chunk at args.offset; args is a table
// {path, offset, len}. offset >= size returns "" (EOF). A short/empty
// read is an error, never silent EOF.
const fetchLuaScript = `
	local fio = require('fio')
	local args = ...
	local path, offset, len = args.path, args.offset, args.len

	local fh, err = fio.open(path, {'O_RDONLY'})
	if not fh then return nil, err end

	local st = fio.stat(path)
	if not st then
		fh:close()
		return nil, 'no profile file: ' .. tostring(path)
	end

	if offset >= st.size then
		fh:close()
		return ''
	end

	local chunk, rerr = fh:pread(len, offset)
	fh:close()

	if chunk == nil then
		if rerr ~= nil then
			return nil, rerr
		end
		return nil, 'short read at offset ' .. tostring(offset) ..
			' (file shrank?)'
	end
	if rerr ~= nil then
		return nil, rerr
	end
	if #chunk == 0 then
		return nil, 'empty read at offset ' .. tostring(offset)
	end
	return chunk
`

// fetchSize asks the instance for the profile file size.
func fetchSize(conn *tarantool.Connection, remotePath string) (int64, error) {
	args := []any{map[string]any{fieldPath: remotePath}}
	req := tarantool.NewEvalRequest(sizeLuaScript).Args(args)

	resp, err := conn.Do(req).Get()
	if err != nil {
		return 0, fmt.Errorf("%w: %w", errStatProfile, err)
	}

	first, luaErr := parseEvalResponse(resp)
	if luaErr != "" {
		return 0, fmt.Errorf("%w: %s", errStatProfile, luaErr)
	}

	if first == nil {
		return 0, fmt.Errorf("%w: %w", errStatProfile, errEmptyResponse)
	}

	size, err := intFromMsgpack(first)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", errStatProfile, err)
	}

	return size, nil
}

// parseFetchChunk turns the raw Eval response of a fetch step into a chunk of
// data, an EOF marker, or an error.
func parseFetchChunk(resp []any) ([]byte, bool, error) {
	if len(resp) > 1 && resp[1] != nil {
		//nolint:err113 // message from Lua
		return nil, false, fmt.Errorf("%v", resp[1])
	}

	if len(resp) == 0 || resp[0] == nil {
		return nil, true, nil
	}

	var chunk []byte

	switch v := resp[0].(type) {
	case []byte:
		chunk = v
	case string:
		chunk = []byte(v)
	default:
		return nil, false, fmt.Errorf("%w: %T", errUnexpectedRespType, resp[0])
	}

	if len(chunk) == 0 {
		return nil, true, nil
	}

	return chunk, false, nil
}

// fetchProfile copies the remote profile into w in chunks via Lua fio:
// the instance may run as another user or in a container.
//
// maxBytes caps the total read; 0 means no cap. Used when stopped_by ==
// "error": the engine did not stop cleanly and the file may still grow;
// session.max_size is the natural cap.
//
// Returns the total copied. Partial writes (n < len(chunk), err == nil)
// are io.ErrShortWrite; offset and total advance by n only.
func fetchProfile(ctx context.Context, conn *tarantool.Connection,
	remotePath string, writer io.Writer, maxBytes int64) (int64, error) {
	var (
		total  int64
		offset int64
	)

	for {
		// Honour ctx: deadline (error path) or Ctrl-C must abort a long fetch.
		select {
		case <-ctx.Done():
			return total, fmt.Errorf("fetch cancelled after %d bytes: %w",
				total, ctx.Err())
		default:
		}

		args := []any{map[string]any{
			fieldPath: remotePath,
			"offset":  offset,
			"len":     fetchChunkSize,
		}}
		req := tarantool.NewEvalRequest(fetchLuaScript).Args(args)

		resp, err := conn.Do(req).Get()
		if err != nil {
			return total, fmt.Errorf("fio read at offset %d: %w", offset, err)
		}

		chunk, eof, err := parseFetchChunk(resp)
		if err != nil {
			return total, fmt.Errorf("fio read at offset %d: %w", offset, err)
		}

		if eof {
			break
		}

		if maxBytes > 0 && total+int64(len(chunk)) > maxBytes {
			return total, fmt.Errorf(
				"%w: read %d bytes, cap is %d "+
					"(engine stop failed — retry 'tt perf stop' later)",
				errProfileStillGrowing, total+int64(len(chunk)), maxBytes)
		}

		written, werr := writer.Write(chunk)

		total += int64(written)
		offset += int64(written)

		if werr != nil {
			return total, fmt.Errorf("write chunk: %w", werr)
		}

		if written != len(chunk) {
			return total, io.ErrShortWrite
		}
	}

	return total, nil
}
