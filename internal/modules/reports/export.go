package reports

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/xuri/excelize/v2"
)

// Render writes rep in the requested format. JSON keeps SI units and UTC;
// CSV/XLSX convert units and timezone according to prefs.
func Render(w io.Writer, rep *Report, f Format, prefs Prefs) error {
	prefs = prefs.normalized()
	switch f {
	case FormatCSV:
		return writeCSV(w, rep.Table, prefs)
	case FormatXLSX:
		return writeXLSX(w, rep, prefs)
	default:
		enc := json.NewEncoder(w)
		return enc.Encode(rep)
	}
}

// FileName returns a download name for the report.
func FileName(rep *Report, f Format) string {
	return fmt.Sprintf("%s-%s-%s.%s", rep.Kind, rep.From.UTC().Format("20060102"), rep.To.UTC().Format("20060102"), f)
}

func writeCSV(w io.Writer, t Table, p Prefs) error {
	cw := csv.NewWriter(w)
	hdr := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		hdr[i] = sanitizeCell(Header(c, p))
	}
	if err := cw.Write(hdr); err != nil {
		return err
	}
	rec := make([]string, len(t.Columns))
	for _, row := range t.Rows {
		for i, c := range t.Columns {
			var v any
			if i < len(row) {
				v = row[i]
			}
			rec[i] = textValue(c, v, p)
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// excelSerial converts a wall-clock time to an Excel 1900 date serial
// without depending on excelize's timezone handling.
func excelSerial(t time.Time) float64 {
	wall := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
	epoch := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	return wall.Sub(epoch).Hours() / 24
}

func writeXLSX(w io.Writer, rep *Report, p Prefs) error {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := tr(p.Language, "kind."+string(rep.Kind))
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return err
	}
	sw, err := f.NewStreamWriter(sheet)
	if err != nil {
		return err
	}
	hdrStyle, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"DDE7F0"}, Pattern: 1}})
	if err != nil {
		return err
	}
	timeFmt := "yyyy-mm-dd hh:mm:ss"
	timeStyle, err := f.NewStyle(&excelize.Style{CustomNumFmt: &timeFmt})
	if err != nil {
		return err
	}
	durFmt := "[h]:mm:ss"
	durStyle, err := f.NewStyle(&excelize.Style{CustomNumFmt: &durFmt})
	if err != nil {
		return err
	}
	numFmt := "0.00"
	numStyle, err := f.NewStyle(&excelize.Style{CustomNumFmt: &numFmt})
	if err != nil {
		return err
	}
	for i, c := range rep.Table.Columns {
		width := 16.0
		switch c.Type {
		case ColTime:
			width = 20
		case ColText, ColJSON:
			width = 24
		}
		if err := sw.SetColWidth(i+1, i+1, width); err != nil {
			return err
		}
	}
	if err := sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 2, TopLeftCell: "A3", ActivePane: "bottomLeft"}); err != nil {
		return err
	}
	// title row with range and timezone, then headers
	title := fmt.Sprintf("%s: %s – %s (%s)", sheet, rep.From.In(p.Location).Format("2006-01-02 15:04"),
		rep.To.In(p.Location).Format("2006-01-02 15:04"), p.Location.String())
	if err := sw.SetRow("A1", []any{excelize.Cell{StyleID: hdrStyle, Value: title}}); err != nil {
		return err
	}
	hdr := make([]any, len(rep.Table.Columns))
	for i, c := range rep.Table.Columns {
		hdr[i] = excelize.Cell{StyleID: hdrStyle, Value: Header(c, p)}
	}
	if err := sw.SetRow("A2", hdr); err != nil {
		return err
	}
	for r, row := range rep.Table.Rows {
		cells := make([]any, len(rep.Table.Columns))
		for i, c := range rep.Table.Columns {
			var v any
			if i < len(row) {
				v = row[i]
			}
			tv := typedValue(c, v, p)
			switch x := tv.(type) {
			case nil:
				cells[i] = nil
			case time.Time:
				cells[i] = excelize.Cell{StyleID: timeStyle, Value: excelSerial(x)}
			case int64:
				if c.Type == ColDuration {
					cells[i] = excelize.Cell{StyleID: durStyle, Value: float64(x) / 86400}
				} else {
					cells[i] = x
				}
			case float64:
				if c.Type == ColCoord {
					cells[i] = x
				} else {
					cells[i] = excelize.Cell{StyleID: numStyle, Value: x}
				}
			case string:
				// typed string cells are never evaluated as formulas by
				// excelize, but keep CSV-equivalent neutralisation so values
				// pasted elsewhere stay inert.
				cells[i] = sanitizeCell(x)
			default:
				cells[i] = fmt.Sprint(x)
			}
		}
		axis, err := excelize.CoordinatesToCellName(1, r+3)
		if err != nil {
			return err
		}
		if err := sw.SetRow(axis, cells); err != nil {
			return err
		}
	}
	if err := sw.Flush(); err != nil {
		return err
	}
	_, err = f.WriteTo(w)
	return err
}
