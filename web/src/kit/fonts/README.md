# The title font

`cantarell-extrabold.woff2` is the one font file of the web application: titles and the one large sentence of a page are drawn with it.

|           |                                                                                                                                                                                                                                |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Font      | Cantarell Extra Bold, version 0.301                                                                                                                                                                                            |
| Copyright | 2009 to 2019, The Cantarell Authors                                                                                                                                                                                            |
| License   | SIL Open Font License 1.1, in `OFL.txt`. It names no reserved font name, so the cut copy keeps the family name. The server's image holds the text at `/srv/licenses/cantarell-OFL.txt`, and the file itself names its license. |
| Home      | <https://gitlab.gnome.org/GNOME/cantarell-fonts>                                                                                                                                                                               |
| Cut from  | `Cantarell-ExtraBold.otf` of the Fedora package `abattis-cantarell-fonts` 0.301-18.fc45, SHA-256 `908c0fcf954e0557b887a95e9b5bbae7bb92ad72bec54c72c71a4f242e8f72c3`                                                            |
| Holds     | Basic Latin, Latin-1, and the dashes, quotes and ellipsis. Any other letter is drawn in the system face.                                                                                                                       |

To make it again: `sh cut.sh /path/to/Cantarell-ExtraBold.otf`. The script checks the file it cuts from, pins the tools, and gives the same bytes each time. `web/gates/font.json` holds the SHA-256 and the size limit that the gate `web-build` compares the shipped file with: a new cut changes that file too, in a reviewed change.
