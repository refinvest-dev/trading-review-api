# API Main의 분석 선택 설정 격리 구현 검증

API Main이 분석 접수와 조회를 제공할지 고르는 설정을 owner runtime에 더했다(2026-12-26). 전에는 여덟 operation의 HTTP가 있어도 Main에서 켤 방법이 없었다.

**운영 활성화가 아니다.** 두 선택은 모두 기본 꺼짐이고 켠 환경은 없다. 새 migration은 없다. Core는 고치지 않았고 분석을 중계하지 않는다.
(후속 2026-12-27: Core 중계를 [core-api#219](https://github.com/refinvest-dev/core-api/pull/219)가 기본 꺼짐으로 더했고, 이 설정으로 켠 Main의 [서비스 E2E](https://github.com/refinvest-dev/integration/blob/cc995ce4514d4057724a9f87f357d707eca8312a/docs/analysis-main-e2e.md)가 통과했다.)
(후속 2026-12-28: `analysisReadEnabled`가 [거래의 근거 조회](ANALYSIS_UNIT_EVIDENCE_READ_VERIFICATION.md)도 연다. 권한은 `getAnalysisUnitEvidenceAllowed`를 따로 준다. 아래의 "여덟"과 "다섯"은 그 전의 수다.)

## 설정

사용법은 [owner runtime 설정](../docs/design/owner-query-runtime.md#분석-접수조회-선택)에 있다.

| 선택 | 여는 것 | 더 필요한 것 |
|---|---|---|
| `analysisReadEnabled` | Run 상태·목록([ADR-102](ANALYSIS_HTTP_VERIFICATION.md)), Review·Metric·ReviewUnit([ADR-106](ANALYSIS_RESULT_READ_VERIFICATION.md)), pair 목록([ADR-107](ANALYSIS_PAIR_READ_VERIFICATION.md)) | 없음 |
| `analysisAdmissionEnabled` | [분석 접수](ANALYSIS_ADMISSION_VERIFICATION.md) | `analysisReadEnabled`, `snowflakeNode`·`snowflakeTimeout`, 환경의 [접수 설정](ANALYSIS_ADMISSION_VERIFICATION.md#설정) |

- 둘로 나눈 까닭: 접수를 닫아도 이미 만든 결과는 보여 줄 수 있어야 한다. 반대로 ADR-106은 결과를 볼 수 없는 채로 접수를 여는 것을 막는다. 그래서 접수만 켜는 구성은 시작을 거절한다.
- caller 권한은 operation마다 하나씩 여덟 개다. `core-api`에만 줄 수 있고, 그 operation의 선택이 꺼져 있으면 시작을 거절한다.

## 구현

| 위치 | 내용 |
|---|---|
| [설정 해석](../internal/bootstrap/owner_runtime.go) | 두 선택, 여덟 권한, 접수와 조회의 관계 |
| [시작](../internal/bootstrap/startup.go) | 접수 설정을 같은 startup snapshot에서 읽고, 조회용 `REPEATABLE READ` Runner를 같은 pool 위에 만든다 |
| [조립](../internal/bootstrap/owner_admission.go) | 다른 operation과 같은 ID 발급기를 쓴다 |
| [route](../internal/bootstrap/analysis_http.go)·[연결](../internal/modules/tradingrecord/internal/composition/owner_admission.go) | 분석 route를 다른 owner operation과 **같은 gate** 뒤에 둔다. 인증·위임·권위 client와 `maxInFlight`를 공유한다 |

독립 조립 `NewAnalysisHTTP`는 자기 권위 client를 가지며 통합 test가 계속 쓴다. route를 만드는 code는 Main과 같다.

## 확인

- [설정 unit test](../internal/bootstrap/analysis_owner_runtime_test.go): 기본 꺼짐, 조회만 켠 구성, 접수에 필요한 값의 누락, 권한마다 하나의 operation, 다른 caller와 꺼진 선택의 거절.
- [실제 API Main process의 통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_main_test.go): 설정 파일과 환경으로 시작한 Main을 TLS로 부른다.
  - 설정이 없으면 여덟 operation이 모두 없고 권위를 부르지 않는다.
  - 조회만 켜면 상태·목록·다섯 결과 조회가 `200`이고 접수는 `404`이며 Run이 생기지 않는다.
  - 둘 다 켜면 접수가 `202`이고 Run ID가 설정한 node의 것이다. 같은 key는 같은 Run을 돌려준다.
  - 권한이 없으면 여덟 모두 `403 CALLER_NOT_ALLOWED`다.
  - Import 목록과 함께 켜도 서로의 path와 scope를 받지 않는다.
  - version set·시간대 version·거래 수 한도의 누락, hash가 다른 version set, 조회 없는 접수는 listen하기 전에 종료 코드 1로 끝난다.

분석 목록이 꺼져 있고 metadata 조회가 켜져 있으면 `GET /books/{bookId}/analysis-runs`는 `404`가 아니라 `401`이다. Book metadata handler가 `/books/` 아래를 모두 맡아
위임 scope를 먼저 확인하기 때문이며, 이 변경 전부터의 동작이다.

## 실행

2026-12-26, Windows 11, 이 검증만을 위한 PostgreSQL 17 cluster(`::1:55484`, `refinvest_integration`, `fsync=off`)다. 기존 DB는 쓰지 않았다.
[U12](ANALYSIS_PIPELINE_VERIFICATION.md#실행)와 같은 저장소 밖 socket overlay를 썼다.

| 검사 | 결과 |
|---|---|
| gofmt, `go vet ./...`(Linux 대상도), `go build`, import 경계, 문서 링크 | 통과 |
| `importcreate`·`bookdeletion` 통합 test 597개(묶음 8개를 동시에) | 통과 583, 실패 0, 건너뜀 14 |
| 나머지 package 71개 | 통과 |
| Compute `main` `61d7dd5`의 실제 process와 접수→발행→ACK→삭제(opt-in) | 통과 |
| 같은 Compute의 결과(거래 200건, 3.5 MB)에서 pair 100개를 목록으로 모두 읽어 payload와 비교(opt-in) | 일치 |

- 결함 16가지를 하나씩 넣었고 test가 15가지를 잡았다. 나머지 하나는 접수 설정의 오류를 무시하는 것으로, 빈 설정을 조립이 다시 거절해 결과가 같다.
- 전체 test를 실행한 뒤 고친 code는 pair 비교 test뿐이며, 그 test와 이를 쓰는 test를 다시 실행했다.
- 실제 Compute와의 두 검사는 독립 조립(`NewAnalysisHTTP`)으로 접수하고 읽었다. 이 설정으로 켠 Main과 실제 Compute를 함께 돌린 것은 아니다.
- 미실행: `go test -race`, Linux(CI), Core를 거친 호출.

## 켜기 전에 남은 것

정본은 Context의 활성화 조건([ADR-102](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md#계약-반영과-활성화-조건),
[ADR-107](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_REVIEW_ANALYSIS_RESULT_SIZE_POLICY.md#활성화-조건))이다. 이 설정을 넣은 것으로 충족되는 조건은 없다.

- (격리 환경에서 완료) Core의 여덟 operation 중계와 실제 Core 권위, Core→Go→Compute 경로의 수용. [서비스 E2E](https://github.com/refinvest-dev/integration/blob/cc995ce4514d4057724a9f87f357d707eca8312a/docs/analysis-main-e2e.md)가 확인한 범위와 확인하지 않은 범위를 따른다. 운영 환경의 수용은 남아 있다.
- 정규화 결과 V2의 활성화. V2 Revision이 없으면 접수가 성공하지 않는다.
- 운영과 비슷한 환경에서 다시 잰 [거래 수 한도](ANALYSIS_TRADE_LIMIT_VERIFICATION.md#권장-값)와 승인한 version set.
- `migrations/analysis`의 적용. **Main은 시작할 때 table이 있는지 확인하지 않는다.** 없으면 시작은 되고 요청이 실패한다.
- `analysis` Worker 모드와 삭제 Worker의 배포. 접수만 열면 Run은 준비 기한 안에 진행되지 않는다.
