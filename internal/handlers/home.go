package handlers

import (
	"net/http"

	"p3_website/internal/config"
	"p3_website/internal/database"
)

type HomeViewData struct {
	Business         config.BusinessInfo
	CMS              map[string]database.SiteContent
	FeaturedProducts []database.Product
	FeaturedProjects []database.PortfolioItem
}

func HandleHome(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	cms := GetSiteContentsMap()

	// Get products for featured hardware section (limit to 4)
	allProducts, _, err := GetShopProducts("", "")
	var featuredProducts []database.Product
	if err == nil {
		if len(allProducts) > 4 {
			featuredProducts = allProducts[:4]
		} else {
			featuredProducts = allProducts
		}
	}

	// Get portfolio items for featured projects section (limit to 3)
	allProjects, _, err := GetPortfolioItems("")
	var featuredProjects []database.PortfolioItem
	if err == nil {
		if len(allProjects) > 3 {
			featuredProjects = allProjects[:3]
		} else {
			featuredProjects = allProjects
		}
	}

	data := HomeViewData{
		Business:         config.Business,
		CMS:              cms,
		FeaturedProducts: featuredProducts,
		FeaturedProjects: featuredProjects,
	}

	Render(w, r, "home.html", data, "home", "PP Electrical & Maintenance — Powering Your Home & Business")
}

type AboutViewData struct {
	Business config.BusinessInfo
	CMS      map[string]database.SiteContent
}

func HandleAbout(w http.ResponseWriter, r *http.Request) {
	cms := GetSiteContentsMap()
	data := AboutViewData{
		Business: config.Business,
		CMS:      cms,
	}

	Render(w, r, "about.html", data, "about", "About Us — PP Electrical & Maintenance")
}
