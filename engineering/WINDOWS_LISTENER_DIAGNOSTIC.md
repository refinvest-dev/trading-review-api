# Windows listener 실패 — 변경 전후 비교와 안전한 진단

작성일: 2026-11-23. 기준 main `00e98681048cf1caf67dcc94397e677f6dcccce5`(PR #120 병합 확인).
[기존 startup 검증](STARTUP_LIFECYCLE_VERIFICATION.md)의 Main 조기 종료와 기존 HTTP 테스트의 10014를 분리 조사했다.
아래는 관측 결과이며 Windows 전체 검증 완료·유발 구성요소 수정/확정 기록이 아니다.

## 확인한 결론

1. **변경 전 코드에서도 10014를 재현했다.** pre-#120 `7406e2b090eb9a06e74184d3e3e1b2e1d405ff69`의 공통 HTTP 테스트가 net.Listen에서 실패했다.
2. 공통 httpserver source/test와 go.mod/sum은 변경 전후 동일하다. 이 stdlib-only package는 변경한 bootstrap/Settings를 import/실행하지 않는다.
3. 동일 변경 후 code의 공통 테스트가 한 fresh process에서는 실패하고 다른 process에서는 통과했다. Main 단독과 강제 종료 시험 뒤 Main도 별도 대조에서는 통과했다. 고정된 순서나 지속적인 Main startup 결함은 확인하지 못했다.
4. **현재 Main 조기 종료를 재현해 listener 단계의 OS 10014임을 확인했다.** 자원 준비 후 listener 생성에서 실패했으며, 이번 관측을 과거 모든 code=1의 원인으로 소급하지 않는다.
5. 별도 fixture DB identity 준비 실패도 발생했다. 이는 Main 호출 전 실패이며 Main/DB 업무 로직 결함이나 10014로 임의 재분류하지 않는다.

10014는 Microsoft가 정의한 WSAEFAULT다. 포트 점유 오류로 치환하지 않는다. 숫자의 의미는 [Microsoft Winsock 오류 문서](https://learn.microsoft.com/en-us/windows/win32/winsock/windows-sockets-error-codes-2)를 따른다.
오류를 유발한 OS/Go runtime/provider/외부 구성요소는 아직 특정하지 않았다. 현재 근거로 특정 제품이나 메모리 결함을 원인으로 지목하지 않는다.

## 비교 조건과 source 고정

- Windows 10.0.26200 / AMD64, Go 1.27.3, CGO_ENABLED=0. 같은 Go executable·cache 설정과 loopback 환경을 사용했다.
- 측정한 Go executable SHA-256: `83b7ba66215e696414fa49462d0db2da4f4cf15c7bebd42f0b189fa04866999d`.
- A: [pre-#120 source](https://github.com/refinvest-dev/trading-review-api/tree/7406e2b090eb9a06e74184d3e3e1b2e1d405ff69).
- B: [post-#120 source](https://github.com/refinvest-dev/trading-review-api/tree/00e98681048cf1caf67dcc94397e677f6dcccce5).
- 두 commit을 git archive로 서로 다른 ignored 임시 디렉터리에 추출했다. 작업 저장소·사용자 변경을 checkout/reset하지 않았다.
- go test는 -count=1·-p=1·-timeout=3m. DB 사용 시험은 loopback refinvest_integration의 test-owned 고유 schema와 REQUIRE_DB=1이다.
- source 내용/환경을 맞췄지만 추출 경로·source path metadata·test executable build ID까지 byte 동일하다고 주장하지 않는다. 결과를 root cause의 완전한 통제 실험으로 확대하지 않는다.

다음 원 bytes SHA-256은 A와 B가 같다.

| 파일 | A=B SHA-256 |
|---|---|
| internal/platform/httpserver/server.go | `09fab0bbaf0ae5e27463465e579b5468bcfc684b6001196110ae2b7fb7111ebb` |
| internal/platform/httpserver/server_test.go | `bf0431ab3cdd31dc2d8dfdd27e7c0fd901b79d364c0cacb89ba75269d05ee3fb` |
| go.mod | `e5ca57456a225be5119b0d4cad1b50b1c310e12147b8ead7a0cdfc3db3b03540` |
| go.sum | `6168e7af702b4936b4f38f470a4c892b8f04312bfeace9caf375a387cf8c03eb` |

## 실제 대조 실행

각 행은 고정한 비교 계획의 별도 process 실행이다. 실패 결과를 버리거나 성공할 때까지 반복한 결과가 아니다.

| 실행 | 결과 |
|---|---|
| 최소 Go listener | net.Listen / ListenConfig(background) / ListenConfig(deadline), tcp4 loopback 각각 3회: 총 9회 성공·Close |
| 최소 Python socket | bind/listen/close 3회 성공 |
| 최소 PowerShell .NET TcpListener | Start/Stop 3회 성공 |
| A1 httpserver 전체 | 3 pass |
| B1 httpserver 전체 | 2 pass, cooperative drain 시험에서 listen/10014 실패 |
| B2 httpserver 전체 | 3 pass |
| A2 httpserver 전체 | 3 pass |
| B Main 단독 | 1 pass |
| B unjoined-handler 시험 뒤 Main | 2 pass |
| A3 bootstrap 전체 | 21 pass |
| B3 bootstrap 임시 진단 variant | 31 pass, Main 시험 fixture의 DB identity 준비 실패. Main 호출/새 listener 진단에 도달하지 않음 |
| A4 httpserver 전체 | 2 pass, cooperative drain 시험에서 listen/10014 실패 |
| B4 httpserver 전체 | 3 pass |

B3 variant는 **임시 복사본에만** syscall/errno 진단과 안전한 test 관측을 추가했다. 반환 오류·분기·retry/timeout은 바꾸지 않았다.
현재 저장소의 새 진단은 아래 별도 실행에서 확인했다. 최소 listener 성공은 HTTP/DB 전체 정상이나 이후 10014 부재를 증명하지 않는다.
반대로 pre-#120 재현과 독립 package의 동일 source는 #120 startup 변경이 이 10014를 새로 도입했다는 설명을 지지하지 않는다.

## 실제 코드 보완과 관측

[startup.go](../internal/bootstrap/startup.go)의 openRuntime/listen 실패에 다음 안전한 추가 로그를 남긴다.

- msg=startup_failed, code=RUNTIME_STARTUP_FAILED.
- stage=resources 또는 listener. 호출 지점의 내부 고정값이며 외부 입력에서 가져오지 않는다.
- errors.As로 syscall.Errno가 실제로 있는 경우에만 숫자 os_error_code. 일반 오류에 0/추정 코드를 추가하지 않는다.
- 원 err.Error/unwrap 문자열·주소·URL·credential은 출력하지 않는다. 기존 Main의 CONFIG_INVALID/RUNTIME_FAILED 요약은 유지한다.

Main 테스트는 안전한 code/stage/숫자만 수집해 종료 코드와 함께 표시한다. startup의 반환 오류·취소/cleanup·listener/address·timeout·readiness 의미는 바꾸지 않았다.
socket 자동 retry·skip·port/ID fallback·보안/OS 전역 설정 변경은 추가하지 않았다. 이 code는 운영 로그이며 public API 오류 registry 변경이 아니다.

최종 구현의 bootstrap/httpserver 대상 실행은 **실패**다: Test pass 36, fail event 4, Test skip 0.
실패 Test 3개와 package failure event 1개를 포함한다.

| 실패 Test | 관측 |
|---|---|
| 기존 API runtime 시험 | 직접 net.Listen/10014 |
| 실제 Main 시험 | 아래 안전한 기록으로 listener/10014 확인 |
| 기존 owner query 시험 | fixture DB identity 준비 실패, Main startup 실행 아님 |

관측한 Main 실패 정보(로그의 필요한 필드만 정리):

```json
{"code":"RUNTIME_STARTUP_FAILED","stage":"listener","os_error_code":10014}
```

이 실행에서는 httpserver 3개 모두 통과했다. 다른 실행의 실패/성공을 합쳐 대상 전체 성공으로 표시하지 않는다.
관측 뒤에는 test 실패 출력에 field name을 붙이는 가독성만 정리했으며 최종 head CI가 그 표현까지 실행한다.

| 추가 검사 | 실제 결과 |
|---|---|
| 새 안전한 진단·Main 실패 관측 전용 시험 | 4 pass·fail/skip 0. raw 원인 비노출·주입한 errno 전달/일반 오류의 OS 필드 부재·CONFIG_INVALID와 resources 실패 구분 |
| architecture | 31 pass·fail/skip 0 |
| build ./cmd/...·vet ./... | 성공 |
| 전체 Go format·임시 modfile tidy -diff | 일치·차이 없음 |

이번에는 전체 로컬 suite를 다시 실행하지 않았다. 위 대상/비교와 최종 PR head의 Linux race·필수 PostgreSQL 전체 CI를 구분한다.
과거 [전체 실패 기록](STARTUP_LIFECYCLE_VERIFICATION.md)은 보존하며 이번 대조 성공으로 대체하지 않는다.

## 재현과 남은 범위

Go 저장소 root와 위 Go 버전에서, DB 시험은 integration 전용 loopback URL/REQUIRE_DB를 안전하게 공급한 뒤 실행한다.
credential을 command argument·문서·로그에 넣지 않는다. 모든 결과를 보존하며 fresh process 간 성공/실패 변화를 기록한다.

```powershell
go test -json -count=1 -p=1 -timeout=3m ./internal/platform/httpserver
go test -json -count=1 -p=1 -timeout=3m -run '^TestMainStartsRealHealthServerAndStopsWithoutActivatingImport$' ./internal/bootstrap
go test -json -count=1 -p=1 -timeout=3m -run '^(TestRuntimeKeepsPoolOpenForUnjoinedHandler|TestMainStartsRealHealthServerAndStopsWithoutActivatingImport)$' ./internal/bootstrap
```

현재 Main 증상의 단계/OS code와 변경 전 재현은 확인했다. 10014를 일으키는 구성요소와 fixture DB 준비 실패의 낮은 수준 원인은 미확정이다.
추가 환경 조사 시 실행물/OS 버전·stage/errno·실행 순서를 보존하고 추측으로 네트워크/보안 설정을 바꾸지 않는다.
사용자/환경 파일 20개 hash·다른 다섯 저장소·변경 범위를 보존했다. helper·상세 log·archive 복사본은 integration의 ignored .integration-data에만 두며 runtime dependency로 쓰지 않는다.
실제 Import 활성화·Core 인증/wire·운영 공급/build/report·DB/ID 인계·E2E는 이번 범위가 아니다.
