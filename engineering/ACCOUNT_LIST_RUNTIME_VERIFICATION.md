# Account 목록 Main 조립·검증

기준일:2026-11-28. Context ADR-087과 [wire 계약](../docs/design/account-list-wire-contract.md)의 명시 목록 capability를 API Main에 연결한다.
[기존 capability 검증](ACCOUNT_LIST_HTTP_VERIFICATION.md)의 업무 Query/Reader·SQL·JWT/profile·응답 제한은 유지한다. 새 endpoint·scope·테이블·migration은 추가하지 않는다.

## 선택과 소유

| 입력 | 동작 |
|---|---|
| 기본 API mode | 기존 health-only |
| `TRADING_REVIEW_API_MODE=owner-query` | `TRADING_REVIEW_OWNER_QUERY_FILE`의 보호된 JSON snapshot을 시작 시 한 번 읽고 TLS listener 준비 |
| `metadataEnabled` | optional boolean, 기본 true. Account/Book 두 단건 GET 선택 |
| `accountListEnabled` | optional boolean, 기본 false. Account 목록 GET 선택 |
| caller `readAllowed` | 기존 필수 boolean, metadata 서비스 권한 |
| caller `listAccountsAllowed` | optional boolean, 기본 false. 목록 서비스 권한 |

목록 전용은 metadataEnabled=false/accountListEnabled=true와 목록 caller 권한을 명시한다. 둘 다 false·null·문자열 boolean·unknown/duplicate key는 거절한다.
선택과 권한은 별개이며 기존 readAllowed를 목록에 상속하지 않는다. 목록 consumer 없이 목록 권한만 켜는 구성도 Gate가 거절한다.
기존 두 GET 파일은 그대로 metadata-only다. 새 필드를 담은 파일은 이전 binary의 closed decoder와 호환되지 않으므로 파일과 build를 함께 관리한다.

[bootstrap](../internal/bootstrap/owner_admission.go)→[모듈 root](../internal/modules/tradingrecord/owner_admission.go)→[private composition](../internal/modules/tradingrecord/internal/composition/account_list_admission.go)에서 선택한 callback만 하나의 Gate에 연결한다.
metadata/list가 **동일 Gate·Core authority client·maxInFlight window**를 사용한다. 목록은 authority를 Tx 밖에서 한 번 확인한 뒤 검증 owner에 묶인 Application/Reader로 실제 PostgreSQL을 조회한다.
요청마다 trust 파일을 읽거나 default-allow authorization을 만들지 않는다. 기존 listener admission 중단→drain/handler join→Gate/client 종료→pool 종료 순서를 재사용한다.
Worker는 standby를 유지한다. `/readyz`의 기술 DB probe 성공을 권한·schema/운영 활성화 증거로 사용하지 않는다.

## 실제 검사

[새 테스트](../internal/bootstrap/account_list_runtime_test.go)는 strict 선택/권한, metadata-only/list-only/both, 권한 없는 목록의 authority 미호출,
실제 PostgreSQL owner/큰 ID/페이지, 실제 TLS listener의 pending authority 요청과 pool 유지·handler join 뒤 종료를 검사한다.
Authority peer는 non-production protocol fixture다. Go Gate의 token 검증 이후 receipt를 응답하며 실제 Core service/Main은 아니다.
fixture는 IPv4/IPv6 loopback SAN을 모두 명시하고 TLS hostname/CA 검증을 유지한다. Main pool에는 임시 fixture schema를 DSN으로 명시 전달한다.

- 전체 `go vet ./...`, `go build ./cmd/...` 성공.
- 전체 `go test -json -p=2 -count=1 -timeout=4m ./...`는 실패. 새 선택/PG/TLS drain 테스트는 통과했지만 기존 bootstrap/httpserver와 Book/Import fixture의 listener/DB 연결에 Windows10014가 재현됐다.
- 첫 신규 테스트 실패에서 fixture IPv6 SAN 누락과 새 pool의 schema 누락을 수정했다. 이 실패를 성공으로 기록하지 않는다. Linux PR head CI 결과는 PR에 연결한다.
- 환경/사용자 파일20개의 hash와 다른 저장소 변경을 보존했다. 전체 성공·성능/heap/OS SLO 또는 실제 서비스 E2E를 주장하지 않는다.

## 현재 후속 수용

[일반 Main16개·snapshot8개 실제 수용](ACCOUNT_LIST_SERVICE_ACCEPTANCE.md)을 각각 연결했다. 실제 Web UI·전체 AL-A·성능/운영은 별도다.

아래는2026-11-28 당시 미실행 범위를 보존한 기록이다. Web #49와 integration #68/#69는 이후 병합됐다.

## 다음 수용 경계

이번 검사는 각 저장소의 Boot/Main 조립과 component 경로다. 실제 일반 Core Main→Go Main→Core authority→Go Guard/SQL의 목록 왕복은 실행하지 않았다.
Core #158/#159와 Go #133은 main에 병합된 상태를 확인했다. Web #49는 미병합이며, Web 포함 E2E 전 `verify-contract-sync.ps1 -IncludeWeb` 통과가 필요하다.
다음에는 integration에서 AL-A01~12의 실제 ingress·가시성/Member 차단·오류/trace·browser abort·slow body·정상/강제 drain을 검증한다.
기존 metadata 서비스 수용 숫자를 목록 성공에 합산하지 않는다. 실제 key/회원 허용·DB history/FK/ID·Core TR writer 중단·backup restore·fleet/부하·운영 인계는 별도다.
