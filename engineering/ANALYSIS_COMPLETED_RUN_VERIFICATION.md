# 완료된 분석 Run의 표현(U9) 격리 구현 검증

[D10-6](../docs/design/analysis-worker/result-reads.md#d10-6-완료-run의-상태목록-표현)의 구현이다(2026-12-25). `COMPLETED` Run의 단건 조회·목록·접수
replay가 공개 `TradingAnalysisRunCompleted`의 `resultId`·`resultHash`·`evidenceHash`·`completedAt`을 싣는다. 전에는 `500`이었다.

**발행(U11)은 포함하지 않는다.** 결과를 발행하는 code가 없어 실제로 `COMPLETED`가 되는 Run은 아직 없다. Main 선택도 바꾸지 않았다([후속](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)).
(후속: [U11](ANALYSIS_PUBLICATION_VERIFICATION.md)이 발행을 구현했고, 그 test가 실제로 발행한 Run을 이 HTTP로 읽는다.)
공개 형태는 Context `3106d56`의 `openapi/core-api.yaml`과 대조했다.

## 구현

| 위치 | 내용 |
|---|---|
| [발행 결과 읽기](../internal/modules/analysis/internal/adapter/postgres/runrow/published_result.go) | 접수와 조회가 함께 쓰는 문장. `PUBLISHED`만 읽는다 |
| [조회](../internal/modules/analysis/runquery/internal/application/query.go) | page의 완료 Run들을 한 문장으로 읽는다. Run과 같은 snapshot이다 |
| [접수](../internal/modules/analysis/admission/internal/application/admit.go) | 기존 Run이 완료됐으면 같은 Tx에서 결과를 읽는다 |
| [응답](../internal/modules/analysis/ownerhttp/internal/adapter/http/analysisrun/response.go) | 네 field. `resultId`는 문자열이다 |

## 규칙

- **완료 Run이 없으면 결과 table을 읽지 않는다.** 완료 Run이 생기기 전에는 `analysis/0012`가 없는 환경에서도 세 operation이 그대로 동작한다.
  U11을 배포하기 전에는 `0012`와 이 변경이 모두 있어야 한다.
- 발행된 결과가 없거나(`STAGING`·`SEALED` 포함) hash 형식이 틀린 `COMPLETED`는 `500 INTERNAL_ERROR`다. 목록은 그 page 전체가 `500`이다.
- 그때 접수 Tx는 rollback하므로 새 key가 남지 않는다.
- 다른 요청에 쓴 key의 `409`는 결과를 읽기 전에 정한다. 삭제 중인 Run은 결과 row가 이미 지워졌어도 `410`이다.
- `SEALED` 결과가 있는 `RUNNING` Run은 결과 field를 내지 않는다.

## 수용 기준

**ARP-A03 통과.** [통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_completed_run_test.go)가 TLS 응답에서 확인했다.

- 완료 둘과 진행 하나가 섞인 목록에서 각 Run이 자기 결과를 싣고, 단건·목록·같은 key·새 key의 응답이 같다. field는 정확히 네 개 늘어난다.
- 결과 없음·`STAGING`·`SEALED`·틀린 hash 둘에서 네 경로가 모두 `500`이고 key가 늘지 않는다.
- 목록을 읽는 중에 발행이나 결과 삭제가 commit돼도 Run과 결과가 같은 snapshot이다.

공개 schema와의 일치는 field 이름과 값으로 확인했다. OpenAPI 검증기를 실행한 것은 아니다. 결과 row는 SQL로 만들었다.

결함 다섯 가지를 넣어 test가 모두 잡는지 확인했다. 발행 상태 조건 제거, 두 hash 바꿈, 접수의 오류 무시와 결과 부재 확인 제거는 통합
test가, 조회의 결과 부재 확인 제거는 단위 test가 잡았다(통합에서는 HTTP 계층이 같은 오류를 한 번 더 막는다).

기존 test 둘을 바꿨다. 결과 없이 `COMPLETED`로 만들던 fixture에 `0012`와 결과를 더했고, 기대값은 그대로다.

## 실행

2026-12-25, Windows 11, Go 1.27.4, 이 검증만을 위한 PostgreSQL 17 cluster(`::1:55483`, `refinvest_integration`)다. 기존 DB는 쓰지 않았다.
[U10](ANALYSIS_RESULT_RECEIPT_VERIFICATION.md#실행)과 같은 저장소 밖 socket overlay를 썼다.

| 검사 | 결과 |
|---|---|
| `go build ./cmd/...`, `go vet ./...`, 바꾼 Go 파일의 gofmt, `internal/architecture` | 통과 |
| `importcreate`·`bookdeletion` 566개(test마다 별도 process, 동시 4개) | 553 통과, 3 실패, 10 skip |
| 나머지 package | 66 통과, 2 실패(`internal/bootstrap`, `internal/platform/httpserver`) |

**실패에 분석 test는 없다.** 실패한 test 여섯 개는 모두 listener를 열지 못했다.

- `bootstrap`의 두 개와 `httpserver`의 하나는 WinError 10014다. 한 번 더 실패한 뒤 단독 실행에서 통과했다.
- `TestImportArtifactUploadMainPersistsDuringDrain`, `TestNormalizationWorkerMainPublishesAnAdmittedRun`,
  `TestImportSessionGETMainIndependentSelection`은 test가 띄운 Main이 listen하지 못했다. 모두 단독 실행에서 한 번 이상 통과했고, 뒤의 둘은
  이 변경이 없는 이전 `main`(`b7d71ab`) 사본에서도 같은 오류로 실패했다.

skip 10개는 별도 환경 변수가 필요한 측정·실제 Compute test와 다른 test가 부르는 보조 process다.

**미실행.** `go test -race`, Linux(CI), 실제 Core 중계, 큰 목록의 지연 측정.
