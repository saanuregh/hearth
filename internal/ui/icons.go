package ui

// Icons of the font that scripts/fonts.py cuts.
const (
	iconAlert    = "\U000F0026"
	iconBack     = "\U000F0141"
	iconCheck    = "\U000F012C"
	iconGo       = "\U000F0142"
	iconLock     = "\U000F033E"
	iconMusic    = "\U000F075A"
	iconNext     = "\U000F04AD"
	iconPause    = "\U000F03E4"
	iconPlay     = "\U000F040A"
	iconPower    = "\U000F0425"
	iconPrevious = "\U000F04AE"
	iconRaise    = "\U000F0143"
	iconSpotify  = "\U000F04C7"
)

func serviceIcon(service string) string {
	if service == "Spotify" {
		return iconSpotify
	}
	return iconMusic
}
