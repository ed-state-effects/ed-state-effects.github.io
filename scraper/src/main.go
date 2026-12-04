package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/PuerkitoBio/goquery"
	"github.com/gocolly/colly/v2"
)

const (
	baseURL    = "https://cdb.sotl.org.uk"
	effectsURL = baseURL + "/effects"

	economiesFile   = "economies.json"
	commoditiesFile = "commodities.json"
)

var dataDir = envString("DATA_DIR", "/data")

type EconomyEffect struct {
	Tonnage float64 `json:"tonnage"`
	Credits float64 `json:"credits"`
}

type CalculationQuality struct {
	Demand *int `json:"demand"`
	Supply *int `json:"supply"`
}

type CommodityEffect struct {
	SupplyQuantity     *float64           `json:"supply_quantity"`
	SupplyPrice        *float64           `json:"supply_price"`
	DemandQuantity     *float64           `json:"demand_quantity"`
	DemandPrice        *float64           `json:"demand_price"`
	CalculationQuality CalculationQuality `json:"calculation_quality"`
}

type Commodity struct {
	ID      int                        `json:"id"`
	Effects map[string]CommodityEffect `json:"effects"`
}

type CommodityLink struct {
	Name string
	ID   int
	URL  string
}

var (
	numberPattern = regexp.MustCompile(`[-+]?\d+(?:\.\d+)?`)
	ratioPattern  = regexp.MustCompile(
		`(?i)([\d.]+)%\s*T\s*([\d.]+)%\s*Cr`,
	)
	qualityPattern = regexp.MustCompile(
		`(?i)(Supply|Demand):\s*(\d+)`,
	)
)

func main() {
	log.Println("Starting CDB scraper")

	economies, commodityLinks := scrapeMainPage()

	if len(economies) == 0 {
		log.Fatal("No economy data collected")
	}

	if err := saveJSON(economiesFile, economies); err != nil {
		log.Fatal(err)
	}

	log.Printf("Saved %d economies to %s",
		len(economies), economiesFile)

	commodities := scrapeCommodities(commodityLinks)

	if len(commodities) == 0 {
		log.Fatal("No commodity data collected")
	}

	if err := saveJSON(commoditiesFile, commodities); err != nil {
		log.Fatal(err)
	}

	log.Printf("Saved %d commodities to %s",
		len(commodities), commoditiesFile)

	log.Println("Scraping completed")
}

// ------------------------------------------------------------
// Main page
// ------------------------------------------------------------

func scrapeMainPage() (
	map[string]map[string]EconomyEffect,
	[]CommodityLink,
) {
	economies := make(map[string]map[string]EconomyEffect)
	var commodityLinks []CommodityLink

	c := colly.NewCollector(
		colly.AllowedDomains("cdb.sotl.org.uk"),
	)

	c.OnError(func(r *colly.Response, err error) {
		log.Printf("Main page error: %v", err)
	})

	c.OnHTML("body", func(e *colly.HTMLElement) {
		doc := e.DOM

		// Find the Effects of States table.
		doc.Find("table").Each(func(_ int, table *goquery.Selection) {
			firstCell := strings.TrimSpace(
				table.Find("tr").First().Find("th, td").First().Text(),
			)

			if !strings.EqualFold(firstCell, "Economy") {
				return
			}

			parseEconomyTable(table, economies)
		})

		// Find commodity links.
		doc.Find(`a[href*="/effects/c/"]`).Each(
			func(_ int, link *goquery.Selection) {
				href, exists := link.Attr("href")
				if !exists {
					return
				}

				name := cleanText(link.Text())
				id, ok := extractID(href)

				if !ok || name == "" {
					return
				}

				commodityLinks = append(commodityLinks, CommodityLink{
					Name: name,
					ID:   id,
					URL:  e.Request.AbsoluteURL(href),
				})
			},
		)
	})

	if err := c.Visit(effectsURL); err != nil {
		log.Fatalf("Cannot visit main page: %v", err)
	}

	log.Printf("Found %d economies and %d commodity links",
		len(economies), len(commodityLinks))

	return economies, commodityLinks
}

func parseEconomyTable(
	table *goquery.Selection,
	result map[string]map[string]EconomyEffect,
) {
	rows := table.Find("tr")

	if rows.Length() < 2 {
		return
	}

	// First row contains economy and state names.
	var states []string

	rows.First().Find("th, td").Each(func(i int, cell *goquery.Selection) {
		if i == 0 {
			return
		}

		states = append(states, rawText(cell))
	})

	// Remaining rows contain economy values.
	rows.Slice(1, rows.Length()).Each(
		func(_ int, row *goquery.Selection) {
			cells := row.Find("th, td")

			if cells.Length() == 0 {
				return
			}

			economyName := rawText(cells.First())

			if economyName == "" {
				return
			}

			economy := make(map[string]EconomyEffect)

			cells.Slice(1, cells.Length()).Each(
				func(i int, cell *goquery.Selection) {
					if i >= len(states) {
						return
					}

					stateName := states[i]
					text := rawText(cell)

					matches := ratioPattern.FindStringSubmatch(text)

					if len(matches) != 3 {
						return
					}

					tonnage, err1 := strconv.ParseFloat(matches[1], 64)
					credits, err2 := strconv.ParseFloat(matches[2], 64)

					if err1 != nil || err2 != nil {
						return
					}

					economy[stateName] = EconomyEffect{
						Tonnage: tonnage,
						Credits: credits,
					}
				},
			)

			result[economyName] = economy
		},
	)
}

// ------------------------------------------------------------
// Commodities
// ------------------------------------------------------------

func scrapeCommodities(
	links []CommodityLink,
) map[string]Commodity {
	result := make(map[string]Commodity)

	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, link := range links {
		wg.Add(1)

		go func(link CommodityLink) {
			defer wg.Done()

			commodity, err := scrapeCommodity(link)

			if err != nil {
				log.Printf("[%s] %v", link.Name, err)
				return
			}

			mu.Lock()
			result[link.Name] = commodity
			mu.Unlock()

			log.Printf("Scraped: %s (ID: %d)",
				link.Name, link.ID)
		}(link)
	}

	wg.Wait()

	return result
}

func scrapeCommodity(link CommodityLink) (Commodity, error) {
	var commodity Commodity

	commodity.ID = link.ID
	commodity.Effects = make(map[string]CommodityEffect)

	c := colly.NewCollector(
		colly.AllowedDomains("cdb.sotl.org.uk"),
	)

	var parseErr error

	c.OnError(func(r *colly.Response, err error) {
		parseErr = err
	})

	c.OnHTML("table", func(e *colly.HTMLElement) {
		if len(commodity.Effects) > 0 {
			return
		}

		table := e.DOM

		header := strings.ToLower(
			cleanText(table.Find("tr").First().Text()),
		)

		if !strings.Contains(header, "supply quantity") ||
			!strings.Contains(header, "demand quantity") {
			return
		}

		parseCommodityTable(table, commodity.Effects)
	})

	if err := c.Visit(link.URL); err != nil {
		return commodity, err
	}

	if parseErr != nil {
		return commodity, parseErr
	}

	if len(commodity.Effects) == 0 {
		return commodity, fmt.Errorf(
			"State Effects table not found",
		)
	}

	return commodity, nil
}

func parseCommodityTable(
	table *goquery.Selection,
	result map[string]CommodityEffect,
) {
	rows := table.Find("tr")

	if rows.Length() < 2 {
		return
	}

	// Resolve columns from their headers instead of relying
	// on a fixed column order.
	columns := make(map[string]int)

	rows.First().Find("th, td").Each(
		func(i int, cell *goquery.Selection) {
			name := strings.ToLower(rawText(cell))
			columns[name] = i
		},
	)

	for _, required := range []string{
		"state",
		"supply quantity",
		"supply price",
		"demand quantity",
		"demand price",
		"calculation quality",
	} {
		if _, ok := columns[required]; !ok {
			return
		}
	}

	rows.Slice(1, rows.Length()).Each(
		func(_ int, row *goquery.Selection) {
			cells := row.Find("th, td")

			getCell := func(name string) string {
				index, ok := columns[name]

				if !ok || index >= cells.Length() {
					return ""
				}

				return rawText(cells.Eq(index))
			}

			state := getCell("state")

			if state == "" {
				return
			}

			quality := parseQuality(
				getCell("calculation quality"),
			)

			result[state] = CommodityEffect{
				SupplyQuantity: parseFloatPointer(
					getCell("supply quantity"),
				),
				SupplyPrice: parseFloatPointer(
					getCell("supply price"),
				),
				DemandQuantity: parseFloatPointer(
					getCell("demand quantity"),
				),
				DemandPrice: parseFloatPointer(
					getCell("demand price"),
				),
				CalculationQuality: quality,
			}
		},
	)
}

// ------------------------------------------------------------
// Helpers
// ------------------------------------------------------------

func parseFloatPointer(value string) *float64 {
	value = strings.TrimSpace(value)

	if value == "" {
		return nil
	}

	n, err := strconv.ParseFloat(value, 64)

	if err != nil {
		return nil
	}

	return &n
}

func parseQuality(value string) CalculationQuality {
	var quality CalculationQuality

	matches := qualityPattern.FindAllStringSubmatch(value, -1)

	for _, match := range matches {
		n, err := strconv.Atoi(match[2])

		if err != nil {
			continue
		}

		switch strings.ToLower(match[1]) {
		case "demand":
			quality.Demand = &n
		case "supply":
			quality.Supply = &n
		}
	}

	return quality
}

func extractID(href string) (int, bool) {
	parts := strings.Split(
		strings.TrimRight(href, "/"),
		"/",
	)

	if len(parts) == 0 {
		return 0, false
	}

	id, err := strconv.Atoi(parts[len(parts)-1])

	return id, err == nil
}

func cleanText(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func saveJSON(filename string, data any) error {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}

	output, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", filename, err)
	}

	// Add a trailing newline.
	output = append(output, '\n')

	filePath := filepath.Join(dataDir, filename)

	// Read existing file before overwriting it.
	previous, err := os.ReadFile(filePath)

	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read existing %s: %w", filename, err)
	}

	hasPrevious := err == nil

	if hasPrevious {
		// Back up the existing file.
		backupPath := filepath.Join(dataDir, "prev_"+filename)

		if err := os.WriteFile(backupPath, previous, 0644); err != nil {
			return fmt.Errorf("backup %s: %w", filename, err)
		}
	}

	// Save freshly generated JSON.
	if err := os.WriteFile(filePath, output, 0644); err != nil {
		return fmt.Errorf("save %s: %w", filename, err)
	}

	// Report whether the contents changed.
	switch {
	case !hasPrevious:
		fmt.Printf("%s: created (no previous version)\n", filename)

	case bytes.Equal(previous, output):
		fmt.Printf("%s: no changes detected\n", filename)

	default:
		fmt.Printf("%s: changes detected\n", filename)
	}

	return nil
}

func rawText(selection *goquery.Selection) string {
	clone := selection.Clone()

	clone.Find("span, img, svg, i").Remove()

	return cleanText(clone.Text())
}

func envString(key string, fallback string) string {
	value := os.Getenv(key)

	if value == "" {
		return fallback
	}

	return value
}
