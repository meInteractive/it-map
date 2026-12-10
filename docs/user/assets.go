// Package userdocs содержит материалы, которые доступны в настройках приложения.
package userdocs

import "embed"

//go:embed manifest.json manifest-go.json API_GO.md DATABASE_MARIADB.md USER_GUIDE_GO.md ADMIN_GUIDE_GO.md TRANSFER_FORMATS_GO.md CODE_GUIDE_GO.md CHANGELOG_GO.md MAINTENANCE_GO.md USER_GUIDE.md ADMIN_GUIDE.md TRANSFER_FORMATS.md CODE_GUIDE.md API.md DATABASE.md CHANGELOG.md MAINTENANCE.md
var Files embed.FS
