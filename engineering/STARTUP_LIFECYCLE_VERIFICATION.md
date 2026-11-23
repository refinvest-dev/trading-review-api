# Main 설정·startup·cleanup 수명 구현 검증

작성일: 2026-11-23. 기준 main `7406e2b090eb9a06e74184d3e3e1b2e1d405ff69`(정책 PR #119 병합 확인).
[ADR-0007](../docs/adr/0007-capability-startup-and-activation.md)의 health-only Main 기술 수명 적용이다.
실제 pin/Import의 Main 등록·인증/업무 readiness·운영 DB/ID 인계·활성화는 포함하지 않는다.

## 변경과 책임

- [Settings](../internal/platform/config/settings.go): 지원 입력을 한 번 읽어 private map에 고정한다. Runtime/ImportPins accessor는 .env/process를 재조회하지 않는다. process 우선·명시 empty·기존 defaults/오류를 유지하고 structured logging은 값을 숨긴다.
- 기존 dotenv/pin wrapper는 각각 Settings를 만드는 호환 API다. 같은 startup은 Settings를 공유해야 하며 두 wrapper를 호출해도 전역 snapshot을 공유하지 않는다. 새 key는 snapshot 목록과 비기본값 consumer 일치 시험을 함께 갱신한다.
- [startup.go](../internal/bootstrap/startup.go): prepareRuntime이 유한 parent를 소유하고 open은 빌려 쓴다. 실제 pool/Runner와 health handler 준비·같은 Context의 net.ListenConfig.Listen·bind 전후 취소 확인을 연결했다. 실패한 listener/pool을 정리하고 Serve를 시작하지 않는다.
- private open/listen 함수 인자는 실제 I/O 경계의 장애 관측에 사용한다. 공개 hook/DI registry·미사용 enable flag·business capability를 추가하지 않았다.
- [Main/Run](../internal/bootstrap/runtime.go): Settings를 읽고 기술 startup 결과를 받아 process Context로 Serve한다. startup budget은 반환 전에 취소되며 요청이 이를 보유하지 않는다. 선행 process 취소의 기존 정상 반환과 startup deadline/구성/bind 실패의 오류 반환을 구분한다.
- 현재 handler는 /livez·/readyz뿐이다. API의 기술 DB ready/Worker standby 503과 module root 경계·Domain/Application/Store/SQL은 유지했다. 환경/의존성·Schema·Core/Compute/Web·제품 계약은 변경하지 않았다.

## 실제 수용 범위

| 정책/IRT | 검사와 한계 |
|---|---|
| RTA-P02 / IRT-A01 | 모든 지원 입력을 비기본값으로 넣은 typed config 일치·입력 key별 1회 lookup, 원 process map/파일을 바꾼 뒤 Runtime(API/Worker)/ImportPins의 불변 값 확인. 명시 empty·nil/누락·값 비노출·기존 dotenv 회귀. 실제 OS 환경 전체의 동시 원자 snapshot은 아님 |
| RTA-P03 / IRT-A02 | open/listen이 같은 startup Context 사용·상위 deadline 미연장·반환 후 startup 취소와 별도 요청 DB ready 확인. Context가 임의 syscall을 강제로 중단하는 보장은 없음 |
| RTA-P04/05 / IRT-A02 | 실제 pool을 만든 뒤 취소·실제 bind 충돌·listen 단계 deadline·실제 bind 뒤 취소에서 nil 결과/Serve 없음·소유 pool 종료·listener Close 확인. listen 지연과 Close 오류만 private I/O 주입이며 실제 OS 장애/강제 syscall 취소 실험은 아님 |
| RTA-P06 / IRT-A07 | 실제 HTTP handler가 Context 취소를 무시할 때 ErrUndrained를 반환하고 pool Ping은 여전히 성공. 테스트가 handler/server/request를 join한 뒤 pool 정리. 기존 httpserver drain/join 회귀 포함 |
| Main 실제 경로 | Main→Settings→Run→단일 startup→실제 HTTP/DB ready, 미사용 pin 값에서 업무 route 404, process 취소 뒤 정상 종료/닫힌 listener를 확인하는 시험 추가. 일반 socket 실패를 포트 종료 성공으로 세지 않고 connection-refused만 허용 |
| IRT-A03/05 | 기존 synthetic 파일/config/root→실제 PostgreSQL Create/replay·Guard 통합을 공유 Settings.Runtime/ImportPins로 연결. 실제 pin/권위의 Main 등록은 아님 |
| RTA-P07~10 / G01~04 | 업무 capability readiness·실제 build/report/승인·Core issuer/current authority·DB/history/registry/seed/restore·단일 writer 운영 인계는 미실행 |

현재 socket 오류가 있는 Windows에서의 각 시험 결과는 아래 실제 실행 기록을 우선한다. 시험 추가/코드 경로와 해당 플랫폼의 성공 증거를 구분한다.
listener bind는 소켓을 만들지만 HTTP Serve/요청 처리는 준비 확인 뒤에 시작한다. 보이는 취소 시점 검증을 모든 외부 신호의 나노초 단위 원자 공개 보장으로 확대하지 않는다.

## 로컬 실행·실패 보존

Go 1.27.3·Windows·CGO_ENABLED=0. DB는 loopback refinvest_integration의 test-owned 고유 schema이며 credential/DB URL은 출력하지 않았다.
pass/fail 수는 go test -json event 기준이며 subtest와 package failure event를 구분한다.

| 검사 | 실제 결과 |
|---|---|
| 최초 대상 4 packages | 181 Test pass·실패 Test 2개·실패 event 4개. 새 startup의 bind 실패(원 syscall 원인 미확인)와 기존 httpserver의 Winsock 10014 |
| bootstrap/httpserver 집중 재검사 | 31 Test pass·실패 event 6개. bind-conflict fixture와 기존 httpserver의 10014, Main의 listener 공개 전 종료 및 parent 그룹 실패 |
| 전체 -p=1 -count=1 -timeout=3m ./... | exit 1, Test pass 1463, fail event 4, Test skip 0 |
| 단계 도달 assertion 보완 후 startup 집중 검사 | exit 0, Test pass 10, fail event 0, Test skip 0 |
| architecture | 31 pass·fail/skip 0 |
| build ./cmd/...·vet ./... | 성공 |
| 전체 format·임시 modfile tidy -diff | gofmt 일치·tidy 차이 없음, 원 mod/sum 보존 |

최종 전체에서 실패한 Test event 이름:

- TestMainStartsRealHealthServerAndStopsWithoutActivatingImport
- TestUncooperativeHandlerIsReportedWithoutPretendingJoined

초기/집중 실패 log를 보존했다. 실패가 난 영역을 구분하고 새 Main HTTP/테스트 join·bind 진단을 보완했으며,
최종 전체 전에 connection-refused의 Windows/POSIX 오류 판정을 명시했다. product/test에 socket 자동 retry·skip·오류 무시는 추가하지 않았다.
전체 검사 뒤에는 실패 시나리오가 실제 pool/bind 단계까지 도달했는지와 의도한 취소 오류를 받았는지 assertion만 강화하고 집중 검사했다.
최종 PR head CI가 이 강화한 assertion을 포함한 전체/race 검사를 실행한다. 위 로컬 전체 결과를 그 이후 assertion까지 실행한 것으로 표시하지 않는다.
Windows 10014의 근본 원인은 이번에 해결/확정하지 않았다. 과거 [installer](IMPORT_PIN_INSTALLER_VERIFICATION.md)·[Snowflake](SNOWFLAKE_ALLOCATION_VERIFICATION.md)의 기록도 유지한다.
Linux race/필수 PostgreSQL·정적 공급 검사는 최종 PR head CI에서 따로 확인한다. CI 성공이 Windows socket 원인 해결을 뜻하지 않는다.

문서 링크/anchor·고정 source·공백/변경 범위와 사용자/환경 파일 20개 hash·다른 다섯 저장소 보존을 검사한다.
helper/상세 log는 integration의 ignored .integration-data에만 둔다. E2E·운영 실행물 측정/승인 발행·실제 DB/ID/role 변경은 수행하지 않았다.

## 후속

Main의 기술 startup 수명과 실제 Import 활성화를 구분한다. Settings.ImportPins/PrepareImportCreator는 명시 API지만 Main이 이를 호출하지 않는다.
IRT-G01~04의 실제 공급·배포/build·채택된 보안/wire와 current authority·DB/ID 인계를 충족한 범위에서 업무 handler와 readiness를 연결해야 한다.
Windows socket 실패는 Linux 수용/문서 merge만으로 Windows 검증 완료로 표시하지 않는다.
후속 [변경 전후 비교/진단](WINDOWS_LISTENER_DIAGNOSTIC.md)에서 pre-#120 코드의 10014 재현과 현재 Main의 listener/10014를 관측했다.
새 stage/숫자 OS 진단은 실패 원문을 노출하지 않는다. 위 과거 실행 결과는 보존하며 유발 구성요소를 해결/확정한 것으로 표시하지 않는다.
