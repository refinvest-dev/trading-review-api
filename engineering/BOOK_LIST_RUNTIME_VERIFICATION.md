# Book 목록 Go Main 연결

Context ADR-088의 Book 목록을 [기존 HTTP capability](BOOK_LIST_HTTP_VERIFICATION.md)에서 일반 API 진입점으로 연결한다.
기본 API mode는 health-only다. `TRADING_REVIEW_API_MODE=owner-query`일 때 기존 보호 TLS snapshot에서 선택과 권한을 읽는다.

| 설정 | 기본값 | 의미 |
|---|---|---|
| `metadataEnabled` | true | 기존 두 단건 조회 준비 |
| `accountListEnabled` | false | Account 목록 준비 |
| `bookListEnabled` | false | Book 목록 준비 |
| caller의 `listBooksAllowed` | false | 해당 caller의 Book 목록 요청 허용 |

Book 단독 선택에는 metadataEnabled=false, bookListEnabled=true, caller의 listBooksAllowed=true를 명시한다.
기존 snapshot은 계속 읽을 수 있다. 새 필드를 포함한 snapshot은 해당 필드를 아는 binary와 함께 관리한다.
선택/권한의 null·문자열·중복·unknown 필드, 빈 선택, route 없는 목록 권한은 시작 전에 거절한다.

모듈 root는 선택한 조회를 하나의 Gate와 Core authority client에 연결한다.
Book 목록과 다른 조회는 동일한 in-flight 한도를 사용한다. 현재 authority 판정 뒤 조회만 PostgreSQL Tx에서 수행한다.
종료 시 신규 요청 접수 차단, HTTP handler join, Gate/authority client 종료, pool 종료 순서를 적용한다.
Core primary의 Book operation 허용은 별도 권한이며 Go의 caller flag로 대체할 수 없다.

[Main 회귀 테스트](../internal/bootstrap/account_list_runtime_test.go)는 Book 단독/혼합 선택, 미선택 route, 권한 비상속,
권한 없는 요청의 callback 미실행, 실제 PostgreSQL 페이지와 TLS 종료 중 공통 슬롯을 검증한다.
로컬에서 Go build·vet과 대상 테스트가 통과했다. 최초 Account TLS listener 기동 실패 뒤 동일 테스트를 재실행해 Account와 Book 모두 통과했다.
TLS authority fixture에 이어 일반 Core·Go 서버의 [Book 목록 실제 수용](BOOK_LIST_SERVICE_ACCEPTANCE.md)을 연결했다. 운영 DB 인계·회원 허용·부하는 별도 수용 대상이다.
