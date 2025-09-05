package models

// TorrentFile represents the structure of a .torrent file
type TorrentFile struct {
	List [][]string `bencode:"announce-list"`
	Info struct {
		Name  string `bencode:"name"`
		Files []struct {
			Path   []string `bencode:"path"`
			Length int64    `bencode:"length"`
		}
	} `bencode:"info"`
}