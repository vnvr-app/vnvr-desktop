// Command genoui builds oui.tsv.gz, the MAC prefix → maker table that
// discovery embeds, from the IEEE MA-L registry:
//
//	curl -o /tmp/oui.csv https://standards-oui.ieee.org/oui/oui.csv
//	go run ./internal/discovery/genoui -in /tmp/oui.csv -out internal/discovery/oui.tsv.gz
//
// Maker names are shortened for a table cell: no legal forms ("Co., Ltd."),
// no city prefixes ("Hangzhou Hikvision Digital Technology" → "Hikvision").
// The registry itself is not kept in the repository.
package main

import (
	"compress/gzip"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"regexp"
	"sort"
	"strings"
)

func main() {
	in := flag.String("in", "", "IEEE oui.csv")
	out := flag.String("out", "oui.tsv.gz", "output")
	flag.Parse()
	f, err := os.Open(*in)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows := map[string]string{}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Fatal(err)
		}
		if len(rec) < 3 || rec[0] != "MA-L" || len(rec[1]) != 6 {
			continue
		}
		// Blocks the IEEE split into MA-M/MA-S, and private ones, name no maker.
		if o := strings.ToLower(rec[2]); strings.Contains(o, "ieee registration authority") || strings.TrimSpace(o) == "private" {
			continue
		}
		if name := Short(rec[2]); name != "" {
			rows[strings.ToUpper(rec[1])] = name
		}
	}
	keys := make([]string, 0, len(rows))
	for k := range rows {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	o, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	zw, _ := gzip.NewWriterLevel(o, gzip.BestCompression)
	fmt.Fprintln(zw, "# MAC prefix → maker, from the IEEE MA-L registry (genoui). Do not edit by hand.")
	for _, k := range keys {
		fmt.Fprintf(zw, "%s\t%s\n", k, rows[k])
	}
	if err := zw.Close(); err != nil {
		log.Fatal(err)
	}
	if err := o.Close(); err != nil {
		log.Fatal(err)
	}
	log.Printf("%d prefixes", len(keys))
}

var (
	space  = regexp.MustCompile(`\s+`)
	legal  = regexp.MustCompile(`(?i)[\s,.]*\b(co\.?,?\s*ltd|co|company|ltd|limited|inc|incorporated|corp|corporation|llc|l\.l\.c|gmbh|ag|s\.?a\.?|s\.?r\.?l\.?|b\.?v\.?|n\.?v\.?|oy|ab|a/s|as|pte|pty|plc|kg|sas|s\.?p\.?a\.?|kft|ltda|s\.?l\.?|sdn\s+bhd|bhd|k\.?k\.?|jsc|ooo|zrt|spol\.?\s*s\s*r\.?o\.?|s\.?r\.?o\.?|group|holdings?)\.?[\s,.]*$`)
	descr  = regexp.MustCompile(`(?i)[\s,]+(technology|technologies|tech|digital|electronics?|communications?|networks?|systems?|international|industrial|intelligent|information|science|sci|&|and)[\s,.]*$`)
	cities = regexp.MustCompile(`(?i)^(shenzhen|hangzhou|guangzhou|beijing|shanghai|zhejiang|guangdong|dongguan|xiamen|fujian|jiangsu|suzhou|chongqing|wuhan|chengdu|nanjing|ningbo|qingdao|tianjin|zhuhai|foshan|hefei|jinan|shandong|sichuan|hunan|changsha|wuxi|zhongshan|huizhou|xi'?an)\s+`)
	paren  = regexp.MustCompile(`\s*\([^)]*\)`)
)

// Short turns a registry organization name into a short maker name.
func Short(s string) string {
	s = strings.NewReplacer("，", ",", "．", ".").Replace(s)
	s = strings.TrimSpace(space.ReplaceAllString(s, " "))
	s = paren.ReplaceAllString(s, "")
	for i := 0; i < 2; i++ {
		s = cities.ReplaceAllString(s, "")
	}
	for {
		t := strings.TrimRight(legal.ReplaceAllString(s, ""), " ,.-")
		if d := strings.TrimRight(descr.ReplaceAllString(t, ""), " ,.-"); len(d) >= 2 {
			t = d
		}
		if t == s || len(t) < 2 {
			break
		}
		s = t
	}
	if len(s) > 40 {
		s = strings.TrimSpace(s[:40])
	}
	return s
}
