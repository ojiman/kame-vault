# Holiday data

`holidays_jp.go` holds the national holidays of Japan (国民の祝日), 1955 to 2027.

- 出典：「国民の祝日について」（内閣府）（<https://www8.cao.go.jp/chosei/shukujitsu/gaiyou.html>）、PDL1.0（<https://www.digital.go.jp/resources/open_data/public_data_license_v1.0>）（2026年12月26日に利用）
- 上記の CSV（<https://www8.cao.go.jp/chosei/shukujitsu/syukujitsu.csv>）を加工して作成（kame-vault プロジェクトによる）。
  Changes: encoding from CP932 to UTF-8, line ends from CRLF to LF, wrapped in
  a Go string. No date or name was changed.

## Update once a year

The Cabinet Office adds the next year's holidays each February. Download the
CSV, convert it as above, replace the string in `holidays_jp.go`, and update
the years and the date in this file. Until then, dates after the last year in
the file are errors, not guesses.
