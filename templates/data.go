package templates

import (
	"encoding/json"
	"reflect"
	"strconv"
	"time"

	"github.com/ottrec/website/pkg/ottrecdata"
	"github.com/ottrec/website/pkg/ottrecexp"
)

// DataDocsLastModified is the date the data site's /docs page content last
// changed, for the sitemap lastmod. Update it when editing the page.
const DataDocsLastModified = "2026-12-09"

// DataParams is the data shared by the data site's pages.
type DataParams struct {
	Base   string                 // absolute site root with a trailing slash (e.g., https://data.ottrec.ca/)
	Latest ottrecdata.DataVersion // newest data version
}

// DataHistoryParams is the data for the data site's history page.
type DataHistoryParams struct {
	DataParams
	Versions []ottrecdata.DataVersion // most recent first
}

// dataSchemaField is a table or column of the simplified dataset schema, with
// its Go, JSON, and CSV names.
type dataSchemaField struct {
	Name, JSON, CSV, Doc string
}

// dataSchemaTable is a table of the simplified dataset schema.
type dataSchemaTable struct {
	dataSchemaField
	Columns []dataSchemaField
}

// dataSchema returns the simplified dataset schema from the [ottrecexp.Data]
// struct tags.
func dataSchema() []dataSchemaTable {
	field := func(f reflect.StructField) dataSchemaField {
		return dataSchemaField{
			Name: f.Name,
			JSON: cutBefore(f.Tag.Get("sjson"), ","),
			CSV:  cutBefore(f.Tag.Get("scsv"), ","),
			Doc:  f.Tag.Get("doc"),
		}
	}
	data := reflect.TypeFor[ottrecexp.Data]()
	tables := make([]dataSchemaTable, data.NumField())
	for i := range data.NumField() {
		table := data.Field(i)
		row := table.Type.Elem().Elem()
		tables[i].dataSchemaField = field(table)
		for j := range row.NumField() {
			tables[i].Columns = append(tables[i].Columns, field(row.Field(j)))
		}
	}
	return tables
}

// dataVersionFilename returns the base download filename for a data version,
// like "2026-12-08_r1".
func dataVersionFilename(ver ottrecdata.DataVersion) string {
	return localFormat(ver.Updated, "2006-01-02") + "_r" + strconv.Itoa(ver.Revision)
}

// dataDatasetLD returns the schema.org Dataset JSON-LD for the data site
// homepage (for Google Dataset Search).
func dataDatasetLD(base string, updated time.Time) any {
	type thing struct {
		Type           string `json:"@type"`
		Name           string `json:"name,omitempty"`
		URL            string `json:"url,omitempty"`
		EncodingFormat string `json:"encodingFormat,omitempty"`
		ContentURL     string `json:"contentUrl,omitempty"`
		Box            string `json:"box,omitempty"`
		Geo            *thing `json:"geo,omitempty"`
	}
	type dataset struct {
		Context             string   `json:"@context"`
		Type                string   `json:"@type"`
		ID                  string   `json:"@id"`
		Name                string   `json:"name"`
		AlternateName       []string `json:"alternateName"`
		Description         string   `json:"description"`
		URL                 string   `json:"url"`
		SameAs              string   `json:"sameAs"`
		IsAccessibleForFree bool     `json:"isAccessibleForFree"`
		Creator             thing    `json:"creator"`
		IsBasedOn           string   `json:"isBasedOn"`
		License             string   `json:"license"`
		DateModified        string   `json:"dateModified,omitempty"`
		TemporalCoverage    string   `json:"temporalCoverage"`
		SpatialCoverage     thing    `json:"spatialCoverage"`
		Keywords            []string `json:"keywords"`
		VariableMeasured    []string `json:"variableMeasured"`
		Distribution        []thing  `json:"distribution"`
	}
	ld := dataset{
		Context: "https://schema.org",
		Type:    "Dataset",
		ID:      base + "#dataset",
		Name:    "City of Ottawa Drop-In Recreation Schedules",
		AlternateName: []string{
			"ottrec dataset",
			"Ottawa drop-in swimming and skating schedules",
		},
		Description:         "Automatically updated dataset of City of Ottawa drop-in recreation schedules across all City recreation facilities, including parsed dates, times, activity names, inferred reservation requirements, special hours, holiday schedules, and cancellation notices.",
		URL:                 base,
		SameAs:              "https://github.com/ottrec/scraper",
		IsAccessibleForFree: true,
		Creator: thing{
			Type: "Person",
			Name: "Patrick Gaskin",
			URL:  "https://github.com/pgaskin",
		},
		IsBasedOn:        "https://ottawa.ca/en/recreation-and-parks",
		License:          base + "#license",
		TemporalCoverage: "2025-01-01/..",
		SpatialCoverage: thing{
			Type: "Place",
			Name: "Ottawa, Ontario, Canada",
			Geo: &thing{
				Type: "GeoShape",
				Box:  "44.96 -76.35 45.54 -75.24",
			},
		},
		Keywords: []string{
			"Ottawa",
			"City of Ottawa",
			"drop-in recreation",
			"swimming schedules",
			"skating schedules",
			"community centres",
			"open data",
		},
		VariableMeasured: []string{
			"Facility location and contact information",
			"Drop-in activity schedule times and effective date ranges",
			"Drop-in activity reservation requirements",
			"Facility notifications, special hours, and cancellations",
		},
		Distribution: []thing{
			{Type: "DataDownload", Name: "Simplified dataset (JSON)", EncodingFormat: "application/json", ContentURL: base + "export/latest.json"},
			{Type: "DataDownload", Name: "Simplified dataset (CSV)", EncodingFormat: "application/zip", ContentURL: base + "export/latest.csv.zip"},
			{Type: "DataDownload", Name: "Raw dataset (Protocol Buffer)", EncodingFormat: "application/x-protobuf", ContentURL: base + "v1/latest/pb"},
		},
	}
	if !updated.IsZero() {
		ld.DateModified = localRFC3339(updated)
	}
	return ld
}

// jsonLD marshals a JSON-LD object, returning "" if it fails.
func jsonLD(v any) string {
	buf, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(buf)
}
