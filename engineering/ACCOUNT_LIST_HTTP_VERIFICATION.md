# Account 목록 admission·HTTP capability 검증

기준일:2026-11-28. [ADR-087 적용](../docs/design/account-list-http-review.md)과
[wire 계약](../docs/design/account-list-wire-contract.md)을 구현한 **Go 모듈 capability의 격리 검증**이다.
기준 Go main은 `d5284f36ed82d9b921dc5d12ea6164e8f1b5ded4`, 제품 계약은
[Context 41d68dc](https://github.com/refinvest-dev/context/blob/41d68dc735e3912932f56f098dd3dbad48034181/docs/TRADING_REVIEW_ACCOUNT_LIST_WIRE_CONTRACT.md)다.
실제 Core issuer/Main을 실행한 목록 E2E나 운영 활성화 보고서가 아니다.

## 조립과 신뢰 경계

- [공개 모듈 API](../internal/modules/tradingrecord/owner_admission.go)의 `Module.NewAccountListAdmission`과 `NewAccountListHTTP`를 별도로 제공한다.
  기존 metadata `Queries`를 확대하지 않고 작은 `owneradmission.AccountLister`를 반환한다. HTTP handler는 목록 경로 하나만 제공한다.
- [private composition](../internal/modules/tradingrecord/internal/composition/account_list_admission.go)은 빌린 pool/Runner와 기존 ListAccounts를 연결한다.
  Gate의 service credential→RS256/고정 profile/actor→별도 caller permission→현재 authority→query decode 순서를 통과한 owner만 소비한다.
- Application의 필수 authorize 함수를 제거하지 않는다. private consumer가 매 호출마다 검증된 owner에 묶인 짧은 authorize closure와 Application service를 만든다.
  closure는 현재 context와 owner 일치를 검사하며 외부에 공개하거나 저장하지 않는다. 원격 authority는 요청당 한 번, 업무 DB Tx 밖에서 호출한다.
  raw OwnerID를 받는 전역 default allow나 business context lookup은 추가하지 않았다.
- [typed Profile](../internal/modules/tradingrecord/internal/port/outbound/authority/profile.go)은 서버 메서드가 선택한다.
  기존 audience 아래 단건 scope와 목록 scope를 분리하고, Expected→authority reply까지 같은 profile을 비교한다.
  zero/unknown은 metadata로 대체하지 않는다. 기존 JWT claim·authority endpoint/request body는 유지한다.
- `ListAccountsAllowed`는 기본 false이며 `ReadAllowed`를 상속하지 않는다. 목록 허용만으로 단건을 허용하지도 않는다.
  close는 owner가 admission 중단·drain/join한 뒤 호출한다. Gate/authority transport만 닫고 빌린 pool은 닫지 않는다.

## Query와 DTO

[HTTP parser](../internal/modules/tradingrecord/ownerread/internal/adapter/http/ownerquery/account_list.go)는 query를 한 번 decode한 뒤
허용 key·중복·canonical ASCII integer·page/size 범위를 검사한다. 미지정만0/20이며 empty/unknown·잘못된 percent/UTF-8·부호·공백·leading zero를 거절한다.
최대 offset은214,748,364,700으로 기존 checked int64 Application/Reader를 유지한다. body/encoding/trailer와 경로 alias를 거절한다.

[목록 encoder](../internal/modules/tradingrecord/ownerread/internal/adapter/http/ownerquery/account_list_response.go)는 내부 AccountPage를 직접 serialize하지 않는다.
정확한4개 page field와5개 item field를 생성하고 canonical bigint ID string·int64 total·page/size echo·개수·중복·상태/문자열·UTC 시각·안정 정렬을 검사한다.
item마다16KiB encoded JSON과 누적2MiB를 검사하고, 항목별 context 및 전체 검증 후200을 쓴다.
최대100×16KiB의 compact 출력은 전체2MiB보다 작지만 두 제한을 각각 유지한다. 기존 단건16KiB cap은 유지한다.
collection의 resource404/410은 unavailable로 변환하며 DB/authority 실패를 빈200으로 바꾸지 않는다. no-store·trace·고정 안전 오류 registry를 재사용한다.

## 실제 검사와 수용 경계

| 범위 | 실행한 증거 | 남은 범위 |
|---|---|---|
| AL-A01~04 관련 Go 측 | 실제 RSA list token, 단건↔목록 교차·미채택 audience·scope 배열/복수·actor, 독립 caller 권한, TLS authority profile mismatch·zero/unknown·Member 거절/취소 검사 | 실제 Kotlin 목록 issuer·Core primary authority state·kid/jti/Member 차단 왕복 |
| AL-A05 | production parser positive6·malformed34 case, 인코딩 alias 중복·max page/size·input callback 우회 거절 | public Core 재구성과400 일치 |
| AL-A06/07 | 실제 PostgreSQL owner/foreign·ACTIVE/ARCHIVED·Account pending/tombstone 제외·Book tombstone의 Account 보존, authority I/O 중 삭제 commit 뒤 새 count/items·범위 밖 실제 total | 전체 삭제 writer/late write·서비스 경합·실제 부하 |
| AL-A08/09 | bigint/max total 무손실·UTC·관계/정렬/중복·잘못된 문자열/시각, encoded item16,384/16,385 bytes·escape/UTF-8 거절, 100개1,600,000 bytes 이상 페이지 성공 | Core 수신 duplicate/unknown JSON·declared/stream cap+1·subscription 취소·slot 회수 |
| AL-A10/11 | 취소 시 body/결과 미반환·deadline 오류·DB relation 부재503·close 뒤 admission 차단·borrowed pool 생존·TLS trace/baggage/no-store·기존 단건 회귀 | browser abort·Core proxy/legacy fallback·실제 목록 Main drain/fleet·browser 인증/CSRF |
| AL-A12 | Module→production Gate/HTTP/Application/Reader→실제 PostgreSQL, 별도 TLS authority contract fixture | 계약 sync 뒤 실제 Core/Main 목록 서비스 수용 |

각 AL-A 전체를 닫는 표가 아니다. TLS authority는 기존 Go protocol fixture이며 Core의 실제 Member DB/JWT verifier가 아니다.
기존 Kotlin issuer vector와 metadata/SQL 회귀는 그대로 보존했다. 과거 단건 Main 수용을 새 목록 서비스 성공으로 합산하지 않는다.

### 검증 명령과 결과

- Go1.27.3에서 대상4개 package `go test -count=1 -timeout=90s` 통과. 새 admission/HTTP/authority test를 포함한다.
- 최종 대량 응답 경계 보강 뒤 전체 실행에서도 위4개 package와 실제 PostgreSQL `tests/integration/owneradmission` package가 모두 통과했다.
- `go vet ./...`와 `go build ./cmd/...` 통과. 전체 실행에 포함된 import/architecture 검사도 통과했다.
- 로컬 전체 `go test -count=1 -timeout=4m ./...`는 **실패**했다. 기존 bootstrap listener에서 Windows10014,
  기존 accountcreate fixture에서 DB identity verification 실패가 관측됐다. `-p=2` 재실행도 같은 두 package에서 실패했다.
  DB 연결 실패의 세부 원인은 기존 helper가 숨기므로10014와 같은 원인이라고 단정하지 않는다. 두 실패 기록을 로컬에 보존했으며 전체 성공으로 보고하지 않는다.
- Windows 로컬은 CGO 비활성 toolchain으로 실행했다. `-race`와 전체 PostgreSQL 최종 판정은 이 PR의 정확 head에 대한 Linux CI 결과로 별도 확인한다.
- 환경/사용자 파일20개의 hash, 다른5개 저장소의 branch/HEAD/수정 상태를 보존 검사한다. 문서 링크/anchor·고정 source·format·공백·변경 범위를 검사한다.

PostgreSQL은 loopback `refinvest_integration`의 고유 disposable schema만 사용했다. 실제 수용 호출에는 production Gate/HTTP/Application/Reader와 RSA/TLS transport를 썼으며,
기존 fixture의 query/DDL만 재사용했다. 이 component 검증을 여러 서비스 E2E로 부르지 않는다.

## 후속 작업

1. Context #89의 consumer snapshot 자동 PR(Core #158·Web #49)을 검토·병합하고 최신 sync를 확인한다. 이번에 snapshot을 직접 apply하지 않았다.
2. Core 목록 issuer/authority profile·명시 caller operation, bounded list client/decoder·proxy/Controller와 lossless DTO를 구현한다.
3. Go의 기존 metadata Main과 독립적인 목록 준비/선택을 연결하고, integration contract sync 후 실제 목록 AL-A01~12를 검증한다.

이번 변경은 Main/config/.env/기존 SQL/DDL을 변경하지 않았다. Core는 여전히 metadata profile만 지원하므로 실제 목록 positive 요청은 아직 지원하지 않는다.
운영 key/Member 초기화·DB history/단일 writer/backup restore·성능/메모리 SLO는 별도 활성화 조건이다.
