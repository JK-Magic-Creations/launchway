package store

import "strings"

// ImageRepositories lists the image repositories builds have produced (the image name without its tag or digest),
// each with the Repository that built it first, so that the inventory can list them as components. The images table
// belongs to the run engine and is not yet a Base table; the list is bounded.
func (i *Inventory) ImageRepositories() (map[string]string, error) {
	out := map[string]string{}
	rows, err := i.env.DB.Query(`SELECT image, project FROM images WHERE image <> '' ORDER BY created_at DESC LIMIT 5000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var image, project string
		if err := rows.Scan(&image, &project); err != nil {
			return nil, err
		}
		repo := imageRepo(image)
		if _, seen := out[repo]; !seen && repo != "" {
			out[repo] = project
		}
	}
	return out, rows.Err()
}

// imageRepo strips the tag and the digest: registry.example/team/app:1.2 and registry.example/team/app@sha256:... are
// both registry.example/team/app.
func imageRepo(image string) string {
	if at := strings.Index(image, "@"); at >= 0 {
		image = image[:at]
	}
	if c := strings.LastIndex(image, ":"); c > strings.LastIndex(image, "/") {
		image = image[:c]
	}
	return strings.TrimSpace(image)
}
