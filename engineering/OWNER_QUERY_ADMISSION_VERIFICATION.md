# 인증된 Owner Query 구현 검증

기준일: 2026-11-24. Context ADR-086의 두 metadata 단건 조회를 위한 production package의
명시 준비/호출을 구현했다. 기존 실험을 runtime에서 import하지 않는다. 준비 API가 생겼으며
Main·업무 HTTP·Core proxy는 연결하지 않았다. [설계/정본과 책임 지도](../docs/design/owner-query-admission.md)를 따른다.

## 실제 구현

- [모듈 root](../internal/modules/tradingrecord/owner_admission.go) → 자기 composition → delegation gate/Core authority adapter를 명시 조립한다.
  [bootstrap](../internal/bootstrap/owner_admission.go)은 기존 Runner/모듈 query를 연결하며 pool은 빌려 쓴다.
- 서비스 credential·서명/정확 profile/caller·Core 현재 authority·token 시간/취소 재확인 후에만
  기존 query가 자기 Tx에서 owner/parent/현재 Guard를 읽는다. raw owner 입력과 positive authority cache는 없다.
- `github.com/golang-jwt/jwt/v5 v5.3.1`이 RS256 원 compact 서명을 검증한다. 기본 claims coercion을
  사용하지 않고 adapter가 header3/claims9/act.sub·정수 시각·단일 audience·TTL60/leeway5를 필수 검사한다.
  `platform/strictjson`은 exact/duplicate/Unicode 검사를 소유하고 제품 scope/issuer 의미는 소유하지 않는다.
- 자체 HTTPS Transport는 표준 CA/hostname 검증·TLS1.2 이상을 유지한다. caller Transport·DialTLS/Verify
  hook, 환경 proxy, redirect, compression, cookie jar를 받지 않는다. 별도 Core credential과 nonce를 사용한다.
- 응답 4096-byte 제한과 no-store/media/status·정확 4/12 fields·nonce/원 token SHA/identity/exp/revision을
  확인한다. deny와 transport/protocol unavailable을 구분하고 raw 원인을 반환하지 않는다.
- key/credential/CA를 준비 시 복사한다. 유한 요청/RPC timeout·동시 admission/connection 수는 명시 Options다.
  초과 admission은 대기 goroutine 없이 거절한다. close는 owner가 요청 drain/join 후 호출하며 새 요청을 거절하고 idle transport를 정리한다.

## 실제 실행

Go 1.27.3/Windows, loopback `refinvest_integration`의 disposable schema에서 검사했다.
테스트 수는 subtest와 fuzz seed를 포함한다. production/개발 DB를 초기화하지 않았다.

| 검사 | 결과/범위 |
|---|---|
| format / module tidy | 통과. jwt/v5를 직접 dependency로 고정 |
| API/Worker build / 전체 vet | 통과 |
| JWT/strict JSON/Core TLS/실제 PostgreSQL/아키텍처 표적 검사 | 136 pass, 0 fail, 0 skip |
| Kotlin issuer | 원 public vector 18개 중 유효4/거절14. production module 조립과 TLS contract fixture까지 연결 |
| 현재 authority/DB Guard | 같은 token의 fresh authority 호출·거절 전환·foreign resource 비노출·authority 대기 중 parent 삭제 commit 후 조회 차단 |
| 전체 기본 병렬 로컬 회귀 | 1587 pass / 7 fail / 0 skip. 실패는 기존 bootstrap·receiptstorage·importcreate의 3 package이며 부모 subtest 집계 포함 |

첫 fixture hash 실패는 Windows CRLF checkout 차이였다. 새 testdata JSON의 LF를 `.gitattributes`로
고정하고 원 Kotlin Git bytes/hash를 다시 검사해 통과했다. token/원 manifest는 변경하지 않았다.
기본 병렬 전체 회귀에서는 Windows socket `10014`·기존 fixture 준비 오류가 관측됐다. 새 인증 테스트는 통과했다.
이 실패를 전체 로컬 성공으로 표시하지 않으며 직렬 재확인/정확 head Linux CI 결과는 PR에서 함께 확인한다.

표적 테스트는 [gate](../internal/modules/tradingrecord/internal/adapter/inbound/delegation/gate_test.go),
[Core adapter](../internal/modules/tradingrecord/internal/adapter/outbound/coreauthority/client_test.go),
[strict JSON](../internal/platform/strictjson/object_test.go),
[조립/DB](../internal/modules/tradingrecord/tests/integration/owneradmission/admission_test.go)를 따른다.
Kotlin 출처·원 hash·이전 실험 기록과 새 검증 범위는 [testdata](../internal/modules/tradingrecord/tests/integration/owneradmission/testdata/README.md)에 구분했다.

## 권한 확인 실패 로그 (2026-12-30)

[실패 진단 로그](../docs/architecture/16-runtime-foundation.md#회원-권한-확인-실패-진단)를 추가했다. 공개 응답·오류 분류·timeout은 그대로이고 재시도는 없다.

- [단계별 검사](../internal/modules/tradingrecord/internal/adapter/outbound/coreauthority/attempt_test.go): 여섯 단계, OS 오류 코드 10014,
  재사용한 연결, 요청 기한 만료를 확인한다. 응답 단계는 HTTP/1.1과 HTTP/2에서 모두 확인한다. 회원 차단과 취소는 관측하지 않는다.
- [조립 검사](../internal/bootstrap/authority_failure_test.go): Main이 쓰는 조립으로 실제 요청을 보내 503 응답과 로그 한 줄을 확인하고,
  token·credential·회원 ID·주소·오류 문구가 로그에 없는지 확인한다. 권한 서버는 fixture이며 실제 Core나 운영 로그 수집을 검증한 것은 아니다.
- Windows에서 vet·import-boundary·전체 테스트를 통과했다. DB가 필요한 테스트는 연결 설정이 없어 skip됐고, `-race`는 로컬에서 실행 파일이 시작되지 않아 확인하지 못했다.

## 검증하지 않은 경계와 다음 작업

TLS server는 contract fixture다. 실제 Core issuer를 이번에 재실행하거나 실제 Core network/Member DB와
Go 조회를 하나의 E2E로 검증하지 않았다. Core #149의 MVC/SQL 검증과 이 Go TLS fixture를 합쳐 실제 서비스 E2E 성공으로 해석하지 않는다.
독립 보안 검토·부하/장애 전환·fleet rotation/reload·회원 초기화/backfill/제어 운영도 별도다.

후속 [두 GET HTTP 경계/검증](OWNER_QUERY_HTTP_VERIFICATION.md)에서 strict header·DTO/error/trace를 명시 Handler로 구현했다.
Request는 내부 ingress 입력이며 HTTP DTO가 아니다. Core browser proxy/인증 오류 mapping·Main 연결은 후속이다. ADR-086의 두 GET에 재처리 원문 중계 정책을 적용하지 않는다.
실제 환경 key/credential·TLS 신뢰 공급, Core 회원 상태/DDL 인계, TR DB history/ID·단일 writer/backup restore와
실제 callback/timeout/cancel 수용을 충족한 뒤 ADR-0007에 따라 Main 활성화를 별도로 연결한다.
목록/쓰기/Import/Worker에 이 위임 profile을 확대 적용하지 않는다.
