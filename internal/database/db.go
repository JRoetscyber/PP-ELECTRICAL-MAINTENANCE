package database

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var DB *sql.DB

// InitDB initializes SQLite database and runs migrations
func InitDB(dbPath string) (*sql.DB, error) {
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return nil, fmt.Errorf("failed to create db directory: %w", err)
	}

	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	db.SetMaxOpenConns(1) // SQLite works best with 1 writer connection

	if err := migrate(db); err != nil {
		return nil, fmt.Errorf("migration failed: %w", err)
	}

	if err := seedDefaultData(db); err != nil {
		log.Printf("Warning: seed error: %v", err)
	}

	DB = db
	return db, nil
}

func migrate(db *sql.DB) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			email TEXT UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			full_name TEXT NOT NULL,
			role TEXT NOT NULL DEFAULT 'admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,

		`CREATE TABLE IF NOT EXISTS products (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			slug TEXT UNIQUE,
			name TEXT NOT NULL,
			category TEXT NOT NULL,
			price REAL NOT NULL DEFAULT 0.0,
			stock INTEGER NOT NULL DEFAULT 0,
			description TEXT,
			symbol TEXT DEFAULT 'bolt',
			image_path TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,

		`CREATE TABLE IF NOT EXISTS quotes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			number TEXT UNIQUE NOT NULL,
			customer TEXT NOT NULL,
			email TEXT NOT NULL,
			phone TEXT NOT NULL,
			address TEXT,
			job_type TEXT NOT NULL,
			notes TEXT,
			vat_rate REAL NOT NULL DEFAULT 15.0,
			subtotal REAL NOT NULL DEFAULT 0.0,
			vat_amount REAL NOT NULL DEFAULT 0.0,
			total REAL NOT NULL DEFAULT 0.0,
			status TEXT NOT NULL DEFAULT 'Draft',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,

		`CREATE TABLE IF NOT EXISTS quote_items (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			quote_id INTEGER NOT NULL REFERENCES quotes(id) ON DELETE CASCADE,
			description TEXT NOT NULL,
			qty INTEGER NOT NULL DEFAULT 1,
			unit_price REAL NOT NULL DEFAULT 0.0,
			total_price REAL NOT NULL DEFAULT 0.0
		);`,

		`CREATE TABLE IF NOT EXISTS invoices (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			number TEXT UNIQUE NOT NULL,
			quote_id INTEGER REFERENCES quotes(id) ON DELETE SET NULL,
			quote_number TEXT,
			customer TEXT NOT NULL,
			email TEXT NOT NULL,
			phone TEXT NOT NULL,
			address TEXT,
			job_type TEXT,
			vat_rate REAL NOT NULL DEFAULT 15.0,
			subtotal REAL NOT NULL DEFAULT 0.0,
			vat_amount REAL NOT NULL DEFAULT 0.0,
			total REAL NOT NULL DEFAULT 0.0,
			status TEXT NOT NULL DEFAULT 'Unpaid',
			due_date TEXT,
			paid_date TEXT,
			payment_reference TEXT,
			notes TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,

		`CREATE TABLE IF NOT EXISTS invoice_items (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			invoice_id INTEGER NOT NULL REFERENCES invoices(id) ON DELETE CASCADE,
			description TEXT NOT NULL,
			qty INTEGER NOT NULL DEFAULT 1,
			unit_price REAL NOT NULL DEFAULT 0.0,
			total_price REAL NOT NULL DEFAULT 0.0
		);`,

		`CREATE TABLE IF NOT EXISTS orders (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			order_number TEXT UNIQUE NOT NULL,
			customer_name TEXT NOT NULL,
			phone TEXT NOT NULL,
			email TEXT NOT NULL,
			delivery_address TEXT NOT NULL,
			total_amount REAL NOT NULL DEFAULT 0.0,
			status TEXT NOT NULL DEFAULT 'Pending EFT',
			payment_reference TEXT,
			notes TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,

		`CREATE TABLE IF NOT EXISTS order_items (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			order_id INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
			product_id INTEGER,
			product_name TEXT NOT NULL,
			unit_price REAL NOT NULL,
			qty INTEGER NOT NULL,
			total_price REAL NOT NULL
		);`,

		`CREATE TABLE IF NOT EXISTS db_requests (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			reference TEXT UNIQUE NOT NULL,
			customer TEXT NOT NULL,
			phone TEXT NOT NULL,
			email TEXT NOT NULL,
			application TEXT NOT NULL,
			supply TEXT NOT NULL,
			board_size TEXT NOT NULL,
			board_type TEXT,
			circuits TEXT,
			protection TEXT,
			automation TEXT,
			special_requirements TEXT,
			file_name TEXT,
			file_path TEXT,
			status TEXT NOT NULL DEFAULT 'Received',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,

		`CREATE TABLE IF NOT EXISTS bookings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			number TEXT UNIQUE NOT NULL,
			customer TEXT NOT NULL,
			phone TEXT NOT NULL,
			email TEXT NOT NULL,
			service TEXT NOT NULL,
			preferred_date TEXT NOT NULL,
			preferred_time TEXT NOT NULL,
			address TEXT,
			notes TEXT,
			status TEXT NOT NULL DEFAULT 'Requested',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,

		`CREATE TABLE IF NOT EXISTS cocs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT UNIQUE NOT NULL,
			coc_number TEXT NOT NULL,
			customer TEXT NOT NULL,
			email TEXT NOT NULL,
			job TEXT NOT NULL,
			issue_date TEXT NOT NULL,
			issued_by TEXT NOT NULL,
			notes TEXT,
			file_name TEXT,
			file_path TEXT,
			status TEXT NOT NULL DEFAULT 'Issued',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,

		`CREATE TABLE IF NOT EXISTS sessions (
			token TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			expires_at DATETIME NOT NULL
		);`,

		`CREATE TABLE IF NOT EXISTS portfolio_items (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			title TEXT NOT NULL,
			slug TEXT UNIQUE NOT NULL,
			category TEXT NOT NULL,
			location TEXT,
			description TEXT,
			challenge TEXT,
			solution TEXT,
			specs TEXT,
			image_url TEXT,
			symbol TEXT DEFAULT 'bolt',
			badge TEXT,
			job_type TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,

		`CREATE TABLE IF NOT EXISTS site_content (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			key TEXT UNIQUE NOT NULL,
			title TEXT NOT NULL,
			value TEXT NOT NULL,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,
	}

	for _, q := range queries {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("error executing query [%s]: %w", q, err)
		}
	}

	// Safe check: Ensure slug and supplier sync columns exist on products table
	existingCols := map[string]bool{}
	infoRows, err := db.Query("PRAGMA table_info(products)")
	if err == nil {
		for infoRows.Next() {
			var cid int
			var colName, colType string
			var notnull, pk int
			var dflt sql.NullString
			if err := infoRows.Scan(&cid, &colName, &colType, &notnull, &dflt, &pk); err == nil {
				existingCols[colName] = true
			}
		}
		_ = infoRows.Close()
	}
	if !existingCols["slug"] {
		_, _ = db.Exec("ALTER TABLE products ADD COLUMN slug TEXT")
	}
	_, _ = db.Exec("CREATE INDEX IF NOT EXISTS idx_products_category ON products(category)")
	_, _ = db.Exec("CREATE INDEX IF NOT EXISTS idx_products_stock ON products(stock)")

	// Remove all Key Electrical synced products and cached images from existing deployments
	var removedKE int64
	if res, delErr := db.Exec("DELETE FROM products WHERE slug LIKE '%-ke-%' OR image_path LIKE '%keyelectric%'"); delErr == nil {
		n, _ := res.RowsAffected()
		removedKE += n
	}
	if existingCols["source"] {
		if res, delErr := db.Exec("DELETE FROM products WHERE source = 'keyelectric'"); delErr == nil {
			n, _ := res.RowsAffected()
			removedKE += n
		}
	}
	if existingCols["external_id"] {
		if res, delErr := db.Exec("DELETE FROM products WHERE external_id LIKE 'ke-%'"); delErr == nil {
			n, _ := res.RowsAffected()
			removedKE += n
		}
	}
	if existingCols["image_url"] {
		if res, delErr := db.Exec("DELETE FROM products WHERE image_url LIKE '%keyelectric%'"); delErr == nil {
			n, _ := res.RowsAffected()
			removedKE += n
		}
	}
	if removedKE > 0 {
		log.Printf("Removed %d Key Electrical products from catalog", removedKE)
	}
	_ = os.RemoveAll("uploads/products/keyelectric")
	_ = os.RemoveAll("static/uploads/products/keyelectric")

	// Backfill any products missing a slug
	pRows, err := db.Query("SELECT id, name FROM products WHERE slug IS NULL OR slug = ''")
	if err == nil {
		type pBackfill struct {
			id   int
			name string
		}
		var toFill []pBackfill
		for pRows.Next() {
			var p pBackfill
			if err := pRows.Scan(&p.id, &p.name); err == nil {
				toFill = append(toFill, p)
			}
		}
		_ = pRows.Close()
		for _, p := range toFill {
			s := Slugify(p.name)
			_, _ = db.Exec("UPDATE products SET slug = ? WHERE id = ?", s, p.id)
		}
	}

	// Normalize legacy emoji symbol values to clean text icon keys
	symbolMigrations := []struct {
		oldSym string
		newSym string
	}{
		{"⚡", "bolt"},
		{"▦", "grid"},
		{"☀", "sun"},
		{"☀️", "sun"},
		{"🔋", "battery"},
		{"PLC", "cpu"},
		{"🖥️", "monitor"},
		{"🛡️", "shield"},
		{"〰️", "cable"},
		{"⚙️", "wrench"},
		{"📜", "award"},
	}
	for _, m := range symbolMigrations {
		_, _ = db.Exec("UPDATE products SET symbol = ? WHERE symbol = ?", m.newSym, m.oldSym)
		_, _ = db.Exec("UPDATE portfolio_items SET symbol = ? WHERE symbol = ?", m.newSym, m.oldSym)
	}

	return nil
}

func randomInitialPassword() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func seedDefaultData(db *sql.DB) error {
	var count int
	var err error
	// Seed or sync primary admin user from ADMIN_EMAIL / ADMIN_PASSWORD
	adminEmail := strings.TrimSpace(strings.ToLower(os.Getenv("ADMIN_EMAIL")))
	adminPass := strings.TrimSpace(os.Getenv("ADMIN_PASSWORD"))
	if adminEmail != "" && adminPass != "" {
		var existingID int
		err := db.QueryRow("SELECT id FROM users WHERE LOWER(email) = ?", adminEmail).Scan(&existingID)
		if err == nil {
			if _, execErr := db.Exec("UPDATE users SET password_hash = ?, role = 'admin' WHERE id = ?", HashPassword(adminPass), existingID); execErr != nil {
				log.Printf("Warning: failed to sync primary admin password: %v", execErr)
			} else {
				log.Println("Synced primary admin account from ADMIN_EMAIL")
			}
		} else {
			if _, execErr := db.Exec(`INSERT INTO users (email, password_hash, full_name, role) 
				VALUES (?, ?, 'Pedrie Roets', 'admin')`, adminEmail, HashPassword(adminPass)); execErr != nil {
				log.Printf("Warning: failed to insert primary admin account: %v", execErr)
			} else {
				log.Println("Seeded primary admin account from ADMIN_EMAIL")
			}
		}
	} else {
		log.Println("ADMIN_EMAIL or ADMIN_PASSWORD not set in environment")
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err == nil && count == 0 {
			fallbackEmail := adminEmail
			if fallbackEmail == "" {
				fallbackEmail = "admin@ppelectrical.local"
			}
			fallbackPass := adminPass
			if fallbackPass == "" {
				fallbackPass = randomInitialPassword()
				log.Println("ADMIN_PASSWORD not set; generated random initial admin password")
			}
			_, _ = db.Exec(`INSERT INTO users (email, password_hash, full_name, role) 
				VALUES (?, ?, 'Pedrie Roets', 'admin')`, fallbackEmail, HashPassword(fallbackPass))
			log.Println("Seeded default admin account")
		}
	}

	// Ensure Jonathan has an admin account synced with JONATHAN_ADMIN_PASSWORD when set.
	// Login email defaults to Jroetscyber@gmail.com and can be overridden with JONATHAN_ADMIN_EMAIL.
	jonEmail := strings.ToLower(strings.TrimSpace(os.Getenv("JONATHAN_ADMIN_EMAIL")))
	if jonEmail == "" {
		jonEmail = "jroetscyber@gmail.com"
	}
	jonPass := strings.TrimSpace(os.Getenv("JONATHAN_ADMIN_PASSWORD"))

	var jonID int
	jonErr := db.QueryRow("SELECT id FROM users WHERE LOWER(email) = ?", jonEmail).Scan(&jonID)
	if jonErr != nil {
		// Migrate the legacy placeholder login to the real email, keeping the same account
		var legacyID int
		if err := db.QueryRow("SELECT id FROM users WHERE LOWER(email) = 'jonathan@ppelectrical.local'").Scan(&legacyID); err == nil {
			if _, execErr := db.Exec("UPDATE users SET email = ? WHERE id = ?", jonEmail, legacyID); execErr != nil {
				log.Printf("Warning: failed to migrate Jonathan admin email: %v", execErr)
			} else {
				jonID = legacyID
				jonErr = nil
				log.Println("Migrated Jonathan admin login to JONATHAN_ADMIN_EMAIL")
			}
		}
	}

	if jonPass != "" {
		if jonErr == nil {
			if _, execErr := db.Exec("UPDATE users SET password_hash = ?, role = 'admin' WHERE id = ?", HashPassword(jonPass), jonID); execErr != nil {
				log.Printf("Warning: failed to sync Jonathan admin password: %v", execErr)
			} else {
				log.Println("Synced Jonathan admin account")
			}
		} else {
			if _, execErr := db.Exec(`INSERT INTO users (email, password_hash, full_name, role)
				VALUES (?, ?, 'Jonathan', 'admin')`, jonEmail, HashPassword(jonPass)); execErr != nil {
				log.Printf("Warning: failed to insert Jonathan admin account: %v", execErr)
			} else {
				log.Println("Seeded Jonathan admin account")
			}
		}
	} else if jonErr != nil {
		_, _ = db.Exec(`INSERT INTO users (email, password_hash, full_name, role)
			VALUES (?, ?, 'Jonathan', 'admin')`, jonEmail, HashPassword(randomInitialPassword()))
		log.Println("JONATHAN_ADMIN_PASSWORD not set; generated random initial password for Jonathan")
	}

	// Seed products if empty
	err = db.QueryRow("SELECT COUNT(*) FROM products").Scan(&count)
	if err == nil && count == 0 {
		defaultProducts := []struct {
			name, cat, desc, symbol string
			price                   float64
			stock                   int
		}{
			{
				name:        "63A Three-Phase Circuit Breaker",
				cat:         "Protection",
				price:       850.00,
				stock:       20,
				desc:        "Three-pole circuit protection for commercial and industrial applications. 10kA breaking capacity.",
				symbol:      "bolt",
			},
			{
				name:        "12-Way Distribution Board",
				cat:         "Distribution Boards",
				price:       1250.00,
				stock:       8,
				desc:        "General-purpose flush/surface distribution board; configured to project specification.",
				symbol:      "grid",
			},
			{
				name:        "5kW Hybrid Solar Inverter (Pure Sine Wave)",
				cat:         "Solar",
				price:       14500.00,
				stock:       5,
				desc:        "High efficiency 48V hybrid inverter with dual MPPT, generator auto-start and Wi-Fi monitoring.",
				symbol:      "sun",
			},
			{
				name:        "5.12kWh Lithium Battery LiFePO4",
				cat:         "Solar",
				price:       18900.00,
				stock:       6,
				desc:        "Wall-mounted or rack-mounted 51.2V 100Ah battery, 6000 cycles at 80% DoD with smart BMS.",
				symbol:      "battery",
			},
			{
				name:        "Industrial PLC Control Unit & I/O",
				cat:         "PLCs & HMIs",
				price:       0.00, // Request Quote
				stock:       4,
				desc:        "Automation equipment supplied and programmed to customer process specification.",
				symbol:      "cpu",
			},
			{
				name:        "7-inch Color HMI Touch Panel",
				cat:         "PLCs & HMIs",
				price:       4850.00,
				stock:       3,
				desc:        "Ethernet, RS485 Modbus HMI screen with custom GUI programming available.",
				symbol:      "monitor",
			},
			{
				name:        "Type 2 Class II Surge Protection Device (SPD)",
				cat:         "Protection",
				price:       650.00,
				stock:       15,
				desc:        "Surge arrester 40kA 4-pole DIN-rail protection for lighting and mains distribution.",
				symbol:      "shield",
			},
			{
				name:        "16mm² 4-Core Armoured SWA Cable (per meter)",
				cat:         "Cables & Accessories",
				price:       185.00,
				stock:       250,
				desc:        "Underground and industrial electrical feed cable, copper conductor with steel wire armour.",
				symbol:      "cable",
			},
		}

		for _, p := range defaultProducts {
			s := Slugify(p.name)
			_, _ = db.Exec(`INSERT INTO products (slug, name, category, price, stock, description, symbol) 
				VALUES (?, ?, ?, ?, ?, ?, ?)`, s, p.name, p.cat, p.price, p.stock, p.desc, p.symbol)
		}
		log.Println("Seeded default electrical & automation products")
	}

	// Seed portfolio items if empty
	err = db.QueryRow("SELECT COUNT(*) FROM portfolio_items").Scan(&count)
	if err == nil && count == 0 {
		defaultPortfolio := []struct {
			title, slug, category, location, desc, challenge, solution, specs, symbol, badge, jobType string
		}{
			{
				title:       "10kW Solar & 15.36kWh Lithium Hybrid Backup",
				slug:        "10kw-solar-lithium-hybrid-backup-nigel",
				category:    "Solar Installation",
				location:    "Nigel, Gauteng",
				desc:        "Complete residential & home workshop solar backup installation ensuring uninterrupted 24/7 power during load shedding and grid instability.",
				challenge:   "Frequent power cuts in Nigel were disrupting home office and metal fabrication workshop operations. High municipal electricity tariffs.",
				solution:    "Engineered and commissioned a high-output 10kW dual-MPPT hybrid inverter coupled with 3x 5.12kWh LiFePO4 battery modules, automatic transfer switch, and smart surge protection.",
				specs:       "10kW Hybrid Inverter • 15.36kWh LiFePO4 Storage • 16x 550W Tier 1 Solar Panels • Certified SANS 10142-1 COC",
				symbol:      "sun",
				badge:       "Featured Solar Case Study",
				jobType:     "Solar Installation",
			},
			{
				title:       "48-Way Three-Phase Industrial DB & Sub-Board Upgrade",
				slug:        "48-way-three-phase-industrial-db-upgrade",
				category:    "Custom Distribution Board",
				location:    "Heidelberg Industrial Area",
				desc:        "Complete redesign, assembly, and compliance wiring of a 48-way main distribution board with surge protection and sub-metering for a commercial warehouse.",
				challenge:   "Outdated fuses, frequent tripping, thermal hot-spots, and non-compliant wiring posing severe fire hazard and insurance invalidation.",
				solution:    "Designed a custom surface-mounted IP65 enclosure, balanced three-phase loading, installed Type 2 SPDs, industrial circuit breakers, and digital energy meters.",
				specs:       "48-Way Steel Enclosure • 160A Main Incomer • Class II Surge Protection • Phase Balance Testing • Full COC",
				symbol:      "grid",
				badge:       "Custom DB Engineering",
				jobType:     "Custom Distribution Board",
			},
			{
				title:       "Automated Conveyor & Packaging PLC Control System",
				slug:        "automated-conveyor-packaging-plc-control-system",
				category:    "Automation / PLC / HMI",
				location:    "Springs, East Rand",
				desc:        "Custom industrial automation control panel with PLC logic, touch HMI interface, variable speed drives (VSD), and emergency interlocks for an automated sorting line.",
				challenge:   "Manual switching was causing conveyor bottlenecks, motor burnout from harsh direct-on-line starts, and zero operational diagnostic feedback.",
				solution:    "Engineered a dedicated 24VDC control panel with programmable logic controller (PLC), 7\" touchscreen HMI, VSD motor speed modulation, and fail-safe safety relays.",
				specs:       "Industrial PLC • 7\" Color HMI • 3x VSD Drives (5.5kW) • Modbus RS485 • Custom Ladder Logic & GUI",
				symbol:      "wrench",
				badge:       "Industrial Automation",
				jobType:     "Automation / PLC / HMI",
			},
			{
				title:       "Commercial Facility Electrical Rewire & COC Certification",
				slug:        "commercial-facility-rewire-coc-certification",
				category:    "Electrical Installation",
				location:    "Brakpan, Gauteng",
				desc:        "Turnkey electrical refurbishment of commercial premises including energy-efficient LED high-bay conversion, circuit rationalization, and issue of an official COC.",
				challenge:   "Building purchase required mandatory Certificate of Compliance (COC), but legacy wiring was degraded and failed earth loop impedance limits.",
				solution:    "Replaced degraded SWA feeds, upgraded earthing spikes, rewired lighting circuits with low-energy LEDs, and provided full test reports and SANS Certificate of Compliance.",
				specs:       "SANS 10142-1 Certified • Earth Loop Impedance Rectification • 40x LED High-Bays • Full Test Documentation",
				symbol:      "award",
				badge:       "Certified SANS COC",
				jobType:     "Electrical Compliance Inspection (COC)",
			},
		}

		for _, item := range defaultPortfolio {
			_, _ = db.Exec(`INSERT INTO portfolio_items 
				(title, slug, category, location, description, challenge, solution, specs, symbol, badge, job_type)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				item.title, item.slug, item.category, item.location, item.desc, item.challenge,
				item.solution, item.specs, item.symbol, item.badge, item.jobType)
		}
		log.Println("Seeded default high-conversion portfolio projects")
	}

	// Seed default site_content entries idempotently using INSERT OR IGNORE
	defaultContent := []struct {
		key, title, val string
	}{
		{
			key:   "announcement",
			title: "Header Announcement Banner",
			val:   "Capitec EFT checkout enabled • Free quotes on Solar & Custom DBs across Gauteng!",
		},
		{
			key:   "tagline",
			title: "Business Subtitle & Core Specialities",
			val:   "Electrical • Automation • Solar • Industrial",
		},
		{
			key:   "lead_headline",
			title: "Quote Funnel Banner Headline",
			val:   "Need Qualified Electrical Engineering or Solar Installation?",
		},
		{
			key:   "lead_subtext",
			title: "Quote Funnel Banner Subtext",
			val:   "From custom 4-to-1000 way distribution boards to residential solar systems and industrial PLC automation, get a formal proposal in minutes.",
		},
		{
			key:   "about_title",
			title: "About Page Title",
			val:   "About PP Electrical & Maintenance",
		},
		{
			key:   "about_subtitle",
			title: "About Page Subtitle",
			val:   "Qualified electrical engineering, solar backup, custom distribution boards, and industrial automation across Nigel & Gauteng.",
		},
		{
			key:   "about_body",
			title: "About Page Body",
			val:   "PP Electrical & Maintenance is a registered electrical contractor based in Nigel, Gauteng, led by Pedrie-John Roets. We deliver SANS 10142-1 compliant residential, commercial, and industrial electrical installations, hybrid solar & lithium battery systems, custom-built distribution boards, and PLC/HMI automation panels.",
		},
		{
			key:   "about_experience",
			title: "About Page Experience",
			val:   "15+ years hands-on experience in industrial automation, commercial reticulation, solar hybrid engineering, and SANS compliance testing.",
		},
		{
			key:   "about_certifications",
			title: "About Page Certifications",
			val:   "Registered Electrical Contractor • SANS 10142-1 Certificate of Compliance (COC) Issuer • Three-Phase & Industrial Automation Specialist",
		},
	}

	for _, sc := range defaultContent {
		_, _ = db.Exec(`INSERT OR IGNORE INTO site_content (key, title, value) VALUES (?, ?, ?)`, sc.key, sc.title, sc.val)
	}

	return nil
}

// CleanUpExpiredSessions removes sessions that have expired
func CleanUpExpiredSessions() {
	if DB == nil {
		return
	}
	_, _ = DB.Exec("DELETE FROM sessions WHERE expires_at < ?", time.Now())
}
