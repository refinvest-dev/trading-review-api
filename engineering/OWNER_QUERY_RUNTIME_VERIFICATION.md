# Owner Query Main·서비스 검증 기록

검증일: 2026-11-26~27. [연결 설계](../docs/design/owner-query-runtime.md), Context ADR-086·Go ADR-0007을 따른다.
생산 설정/운영 인계가 아닌 명시 Main 연결과 synthetic 서비스 수용이다.

## 구현

API는 기본 health-only다. `TRADING_REVIEW_API_MODE=owner-query`와 절대 로컬 경로의
`TRADING_REVIEW_OWNER_QUERY_FILE`을 함께 지정하면 같은 startup parent에서 bounded trust snapshot·TLS·pool/Runner·
기존 authenticated Handler를 준비한다. 준비가 실패하면 listener를 공개하지 않는다.
Worker는 API 설정으로 job/route를 켜지 않는다. 사용자 authority를 readiness probe/lease로 사용하지 않는다.
TLS1.2 이상·HTTP/1.1·살아 있는 TCP 연결 상한과 Handler admission을 구분하고,
요청 drain/join 뒤 authority client→pool 순서로 정리한다. ErrUndrained에서는 빌린 자원을 먼저 닫지 않는다.

파일은64KiB·regular/local path·Root containment·strict JSON/PEM·자격 분리·유한 budget을 확인한다.
보호된 파일/부모 ACL·filesystem I/O 선점·fleet rotation/배포 승인을 검증한 것은 아니다.
Core signing private key는 Go에 공급하지 않고 Go TLS server key만 해당 snapshot에 포함한다.

## Go 로컬·CI

컴파일·API/Worker build·vet을 통과했다. 첫 대상 검사는104 pass/5 fail/0 skip,
전체 검사는1652 pass/10 fail/0 skip이었다. Windows10014의 listener/connect 오류와 DB identity 확인 실패를
성공으로 계산하지 않는다. 실제 로그에서 generic DB identity 실패의 근본 원인까지 전부 확정한 것은 아니다.
신규 설정 snapshot·closed JSON/PEM·credential 분리·실제 TLS mount·자원 종료와 연결 admission 검사를 추가했다.
잘못된 JSON mutation이 공유 backing array를 바꾸지 않도록 테스트 입력도 독립 복사했다.

구현 commit `34bf2c7608d866127601981c4db66362785e2912`의
[Linux race·필수 PostgreSQL CI](https://github.com/refinvest-dev/trading-review-api/actions/runs/45841016707/job/139982347326)와
[정적 pin 검사](https://github.com/refinvest-dev/trading-review-api/actions/runs/45841016950/job/139982347552)는 성공했다.
후속 문서/테스트 보완의 CI는 해당 PR의 정확 head를 별도로 확인한다.

## 실제 Core→Go→Core 서비스 E2E

선행 [Core #150](https://github.com/refinvest-dev/core-api/pull/150)·
[실제 Core fixture #151](https://github.com/refinvest-dev/core-api/pull/151)·
[integration harness #64](https://github.com/refinvest-dev/integration/pull/64)를 사용했다.
Core의 실제 RefinvestApplication을 test-classpath launcher로 실행하고 Go의 실제 cmd/api를 별도 process로 실행했다.
Spring Security·RS256 issuer/verifier·Core proxy/primary JDBC authority·Go owner/parent/Guard를 mock하지 않았다.
이는 Core production entrypoint/Bean 공급·운영 활성화의 수용과 구분한다.

계약 sync(-IncludeWeb)·Core source migration21개/authority candidate·새 schema·별도 생성 CA/server/signing key를 사용했다.
Web UI는 실행하지 않았다. 첫 실행은 sync120초 timeout으로 DB/service 준비 전에 실패했다.
sync를600초로 구분하고 소유 process tree 정리·단계 기록을 보완했다. 다음 시도는 Core 기동 후 TLS probe 실패였다.
fixture CA/server subject 분리·명시 PKCS12 alias와 probe 진단 보완 뒤 11개 시나리오가 통과했다.

| 실제 확인 | 범위 |
|---|---|
| 인증·DTO | 실제 principal→새 위임→Core authority→Go DB, 큰 ID/parent와 Account5·Book9 |
| 소유권·browser | foreign/absent404·ADMIN 우회 없음, browser401·POST CSRF403·입력400 |
| 현재 권위 | Member 차단 commit 후403/재허용, key 차단과 authority 미준비503 |
| readiness/Guard | authority 장애 중 기술 ready, ARCHIVED metadata·현재 parent 삭제410 |
| callback | Core servlet thread4개에서8개 동시 요청 완료. 운영 처리량/SLO가 아님 |
| deadline·abort | 실제 TR table lock 아래504, browser disconnect 뒤 request budget 안의 SQL 대기 정리 |
| 안전한 중계 | Go credential restart 후 internal401→public502, legacy fallback 없음 |
| trace·부작용 | trace child/ID 유지·baggage 비전달, idempotency/Import row 미생성 |
| 정리 | 소유 process 종료·자신의 schema 제거. Windows 강제 종료를 graceful drain으로 해석하지 않음 |

초기 성공의 Go source는 위34bf2c7, Core는`2c9edaf049fa0106ac6f81205f2d6ff038670412`이며
integration은05e1bfd base에 fixture TLS/진단 보완을 적용한 working tree였다. 정확한 harness source hash와
재현 source/증적은 integration 기록을 확인한다. 문서 merge/다른 PR CI로 E2E를 추정한 결과가 아니다.

## 후속 일반 Core Main·snapshot 교체 수용

기준일2026-11-28. [Core 일반 Main16개](https://github.com/refinvest-dev/core-api/blob/4537dd3a83d7b3b8040b503f54bb70a1d6dbf7cc/engineering/OWNER_QUERY_MAIN_VERIFICATION.md)·[snapshot 교체/fleet13개](https://github.com/refinvest-dev/core-api/blob/4537dd3a83d7b3b8040b503f54bb70a1d6dbf7cc/engineering/OWNER_QUERY_ROTATION_VERIFICATION.md)를 후속 격리 수용했다. 같은 build의 trust 구성 세대 검증이며 실제 secret/회원/DB/단일 writer/운영 인계는 별도다.
[fleet 고정 실행 증적](https://github.com/refinvest-dev/integration/blob/e380b0faedf15f4f9e8fbe1e515bb0ca04b89883/evidence/owner-query-service/2026-11-28-fleet.json)은 Core `0f8491d21e63ed5534ed59cc7749b0fe400ac27a`·Go `67e5e0df6885a2619b5c484a1f2ee5d58e7cd6cf`·harness `208889a01af8d867aa8d620600d304d2e1182a6b`와 실제 binary/source SHA를 기록한다.
일반 Core bootJar의 opt-in root·primary pool/SQL·callback drain을 확인했고, 후속 Core2/Go2는 key/양방향 자격 overlap·순차 교체·VERIFY_ONLY·현재 권위 commit·손상 입력 거절·retirement를 검증했다.
기존 fixture11개·일반 Main16개·fleet13개는 별도 실행이며 합산하지 않는다. Go의 업무 scope·runtime code는 이번 문서 갱신으로 늘어나지 않는다.
Core 정상 drain과 Go의 Windows 강제 cleanup을 구분하고, mixed binary·운영 routing/ACL/KMS·TLS CA/서버 key 교체는 미실행이다.

## 남은 범위

운영 key/credential·신뢰 ACL·교체/철회·회원 초기화/backfill·실제 DB history/ID·Core TR writer/Worker 인계·
backup restore·배포/전체 부하·운영 timeout 수용은 별도다. Core 기본 proxy와 Go 기본 health-only를 유지한다.
목록/쓰기/Import/Worker에 read scope를 확대하지 않았고 실제 인계 DB에 migration을 실행하지 않았다.
