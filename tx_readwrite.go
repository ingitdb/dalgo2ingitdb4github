package dalgo2ghingitdb

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/pelletier/go-toml/v2"

	dalrecord "github.com/dal-go/record"
	"github.com/ingitdb/ingitdb-go/ingitdb"
	"gopkg.in/yaml.v3"
)

var _ dal.ReadwriteTransaction = (*readwriteTx)(nil)

type readwriteTx struct {
	readonlyTx
	// encodeRecordFn is the function used to encode record content.
	// It defaults to encodeRecordContent and can be replaced in tests to
	// inject encode failures into otherwise-unreachable branches.
	encodeRecordFn func(map[string]any, ingitdb.RecordFormat) ([]byte, error)
}

func (r readwriteTx) Set(ctx context.Context, record dalrecord.Record) error {
	colDef, recordKey, err := r.resolveForWrite(ctx, record.Key())
	if err != nil {
		return err
	}
	recordPath := resolveRecordPath(colDef, recordKey)
	record.SetError(nil)

	switch colDef.RecordFile.RecordType {
	case ingitdb.MapOfRecords:
		content, sha, found, readErr := r.db.fileReader.readFileWithSHA(ctx, recordPath)
		if readErr != nil {
			return readErr
		}
		var allRecords map[string]map[string]any
		if !found {
			allRecords = make(map[string]map[string]any)
			sha = ""
		} else {
			parseErr := error(nil)
			allRecords, parseErr = ingitdb.ParseMapOfRecordsContent(content, colDef.RecordFile.Format)
			if parseErr != nil {
				return parseErr
			}
		}
		data, convErr := dalrecord.DataToMap(record.Data())
		if convErr != nil {
			return convErr
		}
		allRecords[recordKey] = ingitdb.ApplyLocaleToWrite(data, colDef.Columns)
		encoded, encodeErr := ingitdb.EncodeMapOfRecordsContent(
			allRecords, colDef.RecordFile.Format, colDef.ID, colDef.ColumnsOrder)
		if encodeErr != nil {
			return encodeErr
		}
		writeErr := r.db.fileReader.writeFile(ctx, recordPath, "ingitdb: set "+colDef.ID+"/"+recordKey, encoded, sha)
		if writeErr != nil {
			return writeErr
		}

	default:
		_, sha, _, readErr := r.db.fileReader.readFileWithSHA(ctx, recordPath)
		if readErr != nil {
			return readErr
		}
		data, convErr := dalrecord.DataToMap(record.Data())
		if convErr != nil {
			return convErr
		}
		encoded, encodeErr := encodeRecordContent(data, colDef.RecordFile.Format)
		if encodeErr != nil {
			return encodeErr
		}
		writeErr := r.db.fileReader.writeFile(ctx, recordPath, "ingitdb: set "+colDef.ID+"/"+recordKey, encoded, sha)
		if writeErr != nil {
			return writeErr
		}
	}
	return nil
}

func (r readwriteTx) Insert(ctx context.Context, record dalrecord.Record, opts ...dal.InsertOption) error {
	_ = opts
	colDef, recordKey, err := r.resolveForWrite(ctx, record.Key())
	if err != nil {
		return err
	}
	recordPath := resolveRecordPath(colDef, recordKey)

	// Delete is idempotent per the dalgo contract: deleting a record that does
	// not exist is a no-op (returns nil).
	switch colDef.RecordFile.RecordType {
	case ingitdb.MapOfRecords:
		content, sha, found, readErr := r.db.fileReader.readFileWithSHA(ctx, recordPath)
		if readErr != nil {
			return readErr
		}
		var allRecords map[string]map[string]any
		if !found {
			allRecords = make(map[string]map[string]any)
			sha = ""
		} else {
			parseErr := error(nil)
			allRecords, parseErr = ingitdb.ParseMapOfRecordsContent(content, colDef.RecordFile.Format)
			if parseErr != nil {
				return parseErr
			}
		}
		if _, exists := allRecords[recordKey]; exists {
			return fmt.Errorf("record already exists: %s/%s: %w", colDef.ID, recordKey, dalrecord.ErrRecordExists)
		}
		record.SetError(nil)
		data, convErr := dalrecord.DataToMap(record.Data())
		if convErr != nil {
			return convErr
		}
		allRecords[recordKey] = ingitdb.ApplyLocaleToWrite(data, colDef.Columns)
		encoded, encodeErr := ingitdb.EncodeMapOfRecordsContent(
			allRecords, colDef.RecordFile.Format, colDef.ID, colDef.ColumnsOrder)
		if encodeErr != nil {
			return encodeErr
		}
		writeErr := r.db.fileReader.writeFile(ctx, recordPath, "ingitdb: insert "+colDef.ID+"/"+recordKey, encoded, sha)
		if writeErr != nil {
			return writeErr
		}

	default:
		_, _, found, readErr := r.db.fileReader.readFileWithSHA(ctx, recordPath)
		if readErr != nil {
			return readErr
		}
		if found {
			return fmt.Errorf("record already exists: %s/%s: %w", colDef.ID, recordKey, dalrecord.ErrRecordExists)
		}
		record.SetError(nil)
		data, convErr := dalrecord.DataToMap(record.Data())
		if convErr != nil {
			return convErr
		}
		encoded, encodeErr := encodeRecordContent(data, colDef.RecordFile.Format)
		if encodeErr != nil {
			return encodeErr
		}
		writeErr := r.db.fileReader.writeFile(ctx, recordPath, "ingitdb: insert "+colDef.ID+"/"+recordKey, encoded, "")
		if writeErr != nil {
			return writeErr
		}
	}
	return nil
}

func (r readwriteTx) Delete(ctx context.Context, key *dalrecord.Key) error {
	colDef, recordKey, err := r.resolveForWrite(ctx, key)
	if err != nil {
		return err
	}
	recordPath := resolveRecordPath(colDef, recordKey)

	// Delete is idempotent per the dalgo contract: deleting a record that does
	// not exist is a no-op (returns nil).
	switch colDef.RecordFile.RecordType {
	case ingitdb.MapOfRecords:
		content, sha, found, readErr := r.db.fileReader.readFileWithSHA(ctx, recordPath)
		if readErr != nil {
			return readErr
		}
		if !found {
			return nil // idempotent: nothing to delete
		}
		allRecords, parseErr := ingitdb.ParseMapOfRecordsContent(content, colDef.RecordFile.Format)
		if parseErr != nil {
			return parseErr
		}
		if _, exists := allRecords[recordKey]; !exists {
			return nil // idempotent: nothing to delete
		}
		delete(allRecords, recordKey)
		toEncode := make(map[string]any, len(allRecords))
		for k, v := range allRecords {
			toEncode[k] = v
		}
		encodeFn := r.encodeRecordFn
		if encodeFn == nil {
			encodeFn = encodeRecordContent
		}
		encoded, encodeErr := encodeFn(toEncode, colDef.RecordFile.Format)
		if encodeErr != nil {
			return encodeErr
		}
		writeErr := r.db.fileReader.writeFile(ctx, recordPath, "ingitdb: delete "+colDef.ID+"/"+recordKey, encoded, sha)
		if writeErr != nil {
			return writeErr
		}

	default:
		_, sha, found, readErr := r.db.fileReader.readFileWithSHA(ctx, recordPath)
		if readErr != nil {
			return readErr
		}
		if !found {
			return nil // idempotent: nothing to delete
		}
		deleteErr := r.db.fileReader.deleteFile(ctx, recordPath, "ingitdb: delete "+colDef.ID+"/"+recordKey, sha)
		if deleteErr != nil {
			return deleteErr
		}
	}
	return nil
}

func (r readwriteTx) SetMulti(ctx context.Context, records []dalrecord.Record) error {
	_, _ = ctx, records
	return fmt.Errorf("%w: not implemented by %s", dal.ErrNotImplementedYet, DatabaseID)
}

func (r readwriteTx) DeleteMulti(ctx context.Context, keys []*dalrecord.Key) error {
	_, _ = ctx, keys
	return fmt.Errorf("%w: not implemented by %s", dal.ErrNotImplementedYet, DatabaseID)
}

// Update applies field-level updates by reading the record, mutating it in
// memory, then writing it back via Set. Updating a non-existent record returns
// record.ErrRecordNotFound (Update is not idempotent, unlike Delete). Preconditions
// are not supported.
func (r readwriteTx) Update(ctx context.Context, key *dalrecord.Key, updates []update.Update, preconditions ...dal.Precondition) error {
	if len(preconditions) > 0 {
		return fmt.Errorf("%w: Update preconditions are not supported by %s", dal.ErrNotSupported, DatabaseID)
	}
	data := map[string]any{}
	rec := dalrecord.NewRecordWithData(key, data)
	if err := r.Get(ctx, rec); err != nil {
		return err
	}
	// Get reports a missing record via record.SetError(<not-found>) and returns
	// nil. record.Error() masks not-found (returns nil), so detect absence via
	// Exists() and surface ErrRecordNotFound (Update is not idempotent).
	if !rec.Exists() {
		return dalrecord.ErrRecordNotFound
	}
	if err := applyUpdates(data, updates); err != nil {
		return err
	}
	return r.Set(ctx, dalrecord.NewRecordWithData(key, data))
}

func (r readwriteTx) UpdateRecord(ctx context.Context, record dalrecord.Record, updates []update.Update, preconditions ...dal.Precondition) error {
	return r.Update(ctx, record.Key(), updates, preconditions...)
}

func (r readwriteTx) UpdateMulti(ctx context.Context, keys []*dalrecord.Key, updates []update.Update, preconditions ...dal.Precondition) error {
	_, _, _, _ = ctx, keys, updates, preconditions
	return fmt.Errorf("%w: not implemented by %s", dal.ErrNotImplementedYet, DatabaseID)
}

func (r readwriteTx) InsertMulti(ctx context.Context, records []dalrecord.Record, opts ...dal.InsertOption) error {
	_, _, _ = ctx, records, opts
	return fmt.Errorf("%w: not implemented by %s", dal.ErrNotImplementedYet, DatabaseID)
}

func (r readwriteTx) ID() string {
	return ""
}

func encodeRecordContent(data map[string]any, format ingitdb.RecordFormat) ([]byte, error) {
	switch format {
	case ingitdb.RecordFormatYAML, ingitdb.RecordFormatYML:
		encoded, err := yaml.Marshal(data)
		if err != nil {
			return nil, fmt.Errorf("failed to encode YAML record: %w", err)
		}
		return encoded, nil
	case ingitdb.RecordFormatJSON:
		encoded, err := json.Marshal(data, jsonv1.DefaultOptionsV1(), jsontext.WithIndent("  "), json.Deterministic(true))
		if err != nil {
			return nil, fmt.Errorf("failed to encode JSON record: %w", err)
		}
		return append(encoded, '\n'), nil
	case ingitdb.RecordFormatTOML:
		encoded, err := toml.Marshal(data)
		if err != nil {
			return nil, fmt.Errorf("failed to encode TOML record: %w", err)
		}
		return encoded, nil
	case ingitdb.RecordFormatCSV:
		return nil, fmt.Errorf("encodeRecordContent does not support csv (single-record write path); csv requires record_type=[]map[string]any and the schema-aware EncodeRecordContentForCollection writer")
	default:
		return nil, fmt.Errorf("unsupported record format %q", format)
	}
}
