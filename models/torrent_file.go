package models

// TorrentDetails represents the structure of a .torrent file
type TorrentDetails struct {
	Info TorrentInfo `bencode:"info" json:"info"`
}

type TorrentFile struct {
	Path   []string `bencode:"path" json:"path"`
	Length int64    `bencode:"length" json:"length"`
}

type TorrentInfo struct {
	Name   string        `bencode:"name" json:"name"`
	Files  []TorrentFile `bencode:"files" json:"files"`
	Length int64         `bencode:"length" json:"length"`
}
