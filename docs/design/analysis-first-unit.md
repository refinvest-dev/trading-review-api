# Analysis 첫 구현 단위와 남은 결정

상태: **조사 결과와 권장안**(2026-12-21). 정책을 채택하지 않으며 업무 code·SQL·wire를 바꾸지 않았다. 아래 권장안은 Context가
채택하기 전까지 제안이다. 계층별 설계는 [Analysis 통합 판정](analysis-decisions.md)에서 시작한다.

대조한 source는 Go `3c4be2f`, Context `020f6d6`(origin/main), Core `5e1fa9c`, Compute `a1c3e52`다. source를 읽었고
서비스나 test를 실행하지 않았다.

후속(2026-12-21): F1을 격리 구현했다. 결과와 남은 한계는 [F1 검증 기록](../../engineering/ANALYSIS_INPUT_VERIFICATION.md)에 있다.
F1-A04는 Compute `a1c3e52`에서 실패하고, 수정이 merge된 main `4da0c9a`에서 통과한다(2026-12-22).

후속(2026-12-23): Context가 [ADR-102](https://github.com/refinvest-dev/context/blob/c8d2f32/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md)(접수·상태·목록)와
[ADR-104](https://github.com/refinvest-dev/context/blob/c8d2f32/docs/TRADING_REVIEW_NORMALIZATION_V2_ADMISSION_POLICY.md)(V2 신규 접수)를
채택했다. 접수와 Run 저장을 [격리 구현](../../engineering/ANALYSIS_ADMISSION_VERIFICATION.md)하고, 이어 상태·목록 조회와 owner
HTTP를 [격리 구현](../../engineering/ANALYSIS_HTTP_VERIFICATION.md)했다. 둘 다 연결하지 않았다. 아래
[미결 결정](#미결-결정) 표의 D1~D3·D5·D7은 이 시점의 상태로 고쳤다. 그 밖의 조사 내용은 구현 전 source 기준이다.

후속(2026-12-23): D8(입력 artifact 저장·grant 교환·정리)과 D9(준비 기한·lease·재시도 예산)의 **설계 결정 문서**를 썼다.
[D8](analysis-worker/input-artifact-storage.md)·[D9](analysis-worker/preparation-deadline-and-leases.md)는 구현과 채택이 아니라 제안이며,
Context가 먼저 정할 질문(C1~C6)과 구현 후속 단위(U1~U5)를 적었다.

후속(2026-12-25): Context [ADR-106](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_REVIEW_ANALYSIS_RESULT_READ_POLICY.md)이 결과 조회 1차
범위(네 operation)를 채택했고 이 조회의 구현과 실제 수용 전에는 접수를 열지 않는다. job 생성 이후의 **설계 결정 문서**
[D13](analysis-worker/poll-grant-and-retry.md)·[D14](analysis-worker/result-publication-and-ack.md)·[D10](analysis-worker/result-reads.md)를 썼다(구현 아님).

후속(2026-12-23): Context [ADR-105](https://github.com/refinvest-dev/context/blob/83be1b1/docs/TRADING_REVIEW_ANALYSIS_PREPARATION_POLICY.md)가
C1~C6을 정했다. `deletionGeneration`은 Run의 실행 fence(접수 `0`, 삭제가 막으면 `1`), 입력 한도 초과는 `ANALYTICS_INPUT_TOO_LARGE`, 입력 파일은
`PSEUDONYMIZED_FINANCIAL`·Revision 수명 상한, Revision hash·count 불일치는 `INTERNAL_ERROR`, 기한 뒤 재전송 성공은 `RUNNING`이다. 보낸 Run의 삭제용
Compute operation은 wire만 채택됐다(C2).
(2026-12-24: Compute가 구현했고 Go 삭제 Worker의 호출은 [U4](../../engineering/ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)가 격리 구현했다.)

## 결론

- 권장 첫 단위는 [F1](#f1-분석-입력-artifact와-identity-생성)이다. 발행된 V2 Revision에서 분석 입력 두 파일과
  `analysisInputHash`를 만든다. 채택된 ADR-069·070만 쓰고 HTTP·Worker·migration이 없다.
- 조사 시점에 분석 접수는 미채택이었다(ADR-078 DRAFT). 이후 ADR-102가 접수·상태·목록을 채택했다. 결과 조회는 DRAFT이며
  채택 전에는 접수를 사용자에게 열지 않는다.

## 지금 있는 것

| 저장소 | 있음 | 없음 |
|---|---|---|
| Go | [V2 결과 수신·보충 입력 발행](normalization-worker/result-v2-supplement.md)(배포 값 V1), [삭제용 분석 code](../../internal/modules/analysis/deletion/deletion.go) | 분석 Worker. 접수·Run 저장([검증](../../engineering/ANALYSIS_ADMISSION_VERIFICATION.md))과 상태·목록·owner HTTP([검증](../../engineering/ANALYSIS_HTTP_VERIFICATION.md))는 격리 구현했고 연결하지 않음 |
| Core | [입력 조립](https://github.com/refinvest-dev/core-api/blob/5e1fa9c/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingAnalyticsInputBuilder.kt), [Revision reader](https://github.com/refinvest-dev/core-api/blob/5e1fa9c/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingAnalyticsRevisionReader.kt), artifact 저장, 삭제의 `analysisRunCount` | 분석 route·중계·Run 저장. 입력 조립을 부르는 production code |
| Compute | [분석 job API](https://github.com/refinvest-dev/compute-api/blob/a1c3e52/src/refinvest/api/routes/trading_analytics_jobs.py)·[Worker](https://github.com/refinvest-dev/compute-api/blob/a1c3e52/docs/ANALYTICS_WORKER_APPLICATION.md) | — |

공개 OpenAPI의 분석 operation 8개는 선언만 있다. Core에 인계할 분석 동작이 없어 Go가 새로 만든다.

## 미결 결정

| ID | 결정 | 채택 상태 | 막는 구현 | 주체 | 권장안 |
|---|---|---|---|---|---|
| D1 | 접수·상태·목록(AP01·05·06 중 해당 범위) | **채택**(ADR-102). 접수 저장과 상태·목록·owner HTTP를 격리 구현 | 최신 포인터·Worker 실패 mapping은 미구현 | Go | Worker를 후속 단위로 구현 |
| D2 | 분석 `versionSetHash` 계산 규칙 | **채택**(ADR-102). 자기 필드를 뺀 JCS SHA-256, 고정 vector | 없음 | — | 구현했고 vector를 재현 |
| D3 | `analysisLogicalKey`의 `ownerScope` 표현 | **채택**(ADR-102). Member ID 10진 문자열, 고정 vector | 없음 | — | 구현했고 vector를 재현 |
| D4 | 현재 VersionSet·tzdb version의 공급 | 시작 설정을 구현. 배포 값 없음 | 접수 | Go·운영 | 필수 시작 설정. `implementationDigest`는 Compute 배포 값과 같아야 함 |
| D5 | 정규화 결과 V2 선택 | **정책 채택**(ADR-104). 값은 V1/V1이며 켜지 않음 | 접수 활성화. 접수 구현은 막지 않음 | 운영 | 켜기 조건을 확인한 뒤 설정을 바꿈([선행 작업](#선행-작업)) |
| D6 | 기존 V1 Revision의 분석 | 재처리 정책만 채택(ADR-080), 구현 없음 | V1 자료의 분석 | 사용자·Context | 자동 변환 없이 원본을 다시 올리게 안내 |
| D7 | Run·Dispatch table | [접수 범위를 작성](../../engineering/ANALYSIS_ADMISSION_VERIFICATION.md#설계). 적용한 환경 없음 | 삭제 정리 | Go | [MIGRATION_PLAN](../../engineering/MIGRATION_PLAN.md#db-인계)대로 `migrations/analysis/`가 소유 |
| D8 | 입력 artifact 저장·grant 교환·정리 | 계약은 ADR-069, `deletionGeneration`·한도 code·보존 등급은 ADR-105. Go 저장·grant·정리는 **설계 결정 문서 작성**([D8](analysis-worker/input-artifact-storage.md)) | Worker 준비·제출 | Go. 보낸 Run의 삭제(C2)는 [U4 격리 구현](../../engineering/ANALYSIS_RUNTIME_DELETION_VERIFICATION.md) | Revision 단위·내용 주소 파일을 Go 소유 root에 저장, 정규화 grant(S1)의 단일 사용 token을 분석 전용 table·route·secret으로 재사용 |
| D9 | 준비 기한·lease·재시도 예산 | 준비 1시간은 ADR-102가 채택하고 접수가 Run에 고정한다. lease·예산은 **설계 결정 문서 작성**([D9](analysis-worker/preparation-deadline-and-leases.md)), 수치는 측정 전 기본값. 기한 뒤 확인된 job은 `RUNNING`(ADR-105 C6). ADR-071 DRAFT | Worker | Go·운영 | 정규화 Worker의 방식. 기한은 새 작업의 시작 기준이며 UNKNOWN은 기한만으로 실패시키지 않고 예산 뒤 보류. ADR-071 hard deadline은 채택하지 않음 |
| D10 | 결과 조회(AP02·03·04·06 나머지, LP05 evidence) | **1차 채택**(ADR-106: Review·Metric·ReviewUnit 네 조회). evidence는 다음 차수 | 네 조회의 구현. 접수 활성화 | Go | [D10 설계 결정 문서](analysis-worker/result-reads.md) 작성. evidence는 미룸 |
| D11 | 실제 Member 권위·Core 중계·scope 등록 | operation profile은 작업본 | HTTP 활성화 | Context·Core | 비활성 유지 |
| D12 | 재처리의 private R2/A2 수명(ADR-073) | DRAFT | 재처리 재분석 | Context | 첫 범위에서 제외 |
| D13 | poll·grant 갱신·재시도 | job 규약은 ADR-069, 상태 표는 ADR-102 | 결과 수신 | Go. 끝낼 수 없는 Run의 종료(C7)는 Context | [설계 결정 문서](analysis-worker/poll-grant-and-retry.md) 작성 |
| D14 | 결과 수신·보존·발행·ACK·결과 삭제 | 전송·검증은 ADR-069, 보존·삭제는 ADR-106, 최신 포인터는 ADR-102 | 결과 조회, 완료 Run의 삭제 | Go. Book 응답의 pointer(C8)는 Context | [설계 결정 문서](analysis-worker/result-publication-and-ack.md) 작성. 원본과 조회 색인을 PostgreSQL에 보존 |

근거: [ADR-078](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/DECISIONS.md)·
[접수 후보](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_REVIEW_ANALYSIS_CONTRACT_DRAFT.md)·
[Versioning](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_VERSIONING.md)·
[Persistence](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_REVIEW_PERSISTENCE.md),
Compute의 [VersionSet 검사](https://github.com/refinvest-dev/compute-api/blob/a1c3e52/src/refinvest/contracts/analytics/identity.py).

## F1. 분석 입력 artifact와 identity 생성

정본은 [Input Identity V1](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md)(ADR-069·070)과
[고정 vector](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/fixtures/trading-analytics/input-identity-v1.json)다.

범위:

- analysis Domain: `InternalAnalysisConfig` 검증과 `analysisConfigHash`, `AnalyticsInputIdentityV1`과 `analysisInputHash`.
  `targetVersionSet`은 받은 값 전체를 쓰고 `versionSetHash`를 계산하지 않는다(D2).
- tradingrecord 공개 contract: 발행된 V2 Revision 하나를 owner·활성 상위·삭제 상태 확인 아래 page 단위로 읽는 조회.
- analysis: `ledgerRevisionContent`와 `reconciliationManifest`를 writer에 쓰면서 size·SHA-256을 계산.
  `coreReferenceId`는 입력으로 받는다.

범위 밖: Run·Dispatch·멱등 key, artifact 저장·grant, Compute 호출, HTTP, Worker, migration, Main 설정.

수용 조건(실행 결과는 [검증 기록](../../engineering/ANALYSIS_INPUT_VERIFICATION.md#결과)):

| ID | 조건 |
|---|---|
| F1-A01 | production code가 고정 vector의 `analysisConfigHash`, `analysisInputHash`, artifact 표본의 size·SHA-256을 다시 만든다. |
| F1-A02 | Config의 누락·추가 field, null, 0 이하 minimum, 잘못된 기간·timezone·enum을 거절한다. |
| F1-A03 | 격리 PostgreSQL에서 Go가 발행한 V2 Revision의 `ledgerContentHash`·`manifestHash`를 다시 계산해 저장 값과 일치한다. record는 `recordId` 순이고 행 수가 count와 같다. |
| F1-A04 | 만든 두 파일을 Compute `a1c3e52`의 입력 검증이 받아들이고 Metric 계산이 입력 오류 없이 끝난다. |
| F1-A05 | V1 Revision, 보충 행 수 불일치, 변조한 record·manifest, 다른 owner, 삭제·비활성 상위를 거절한다. 읽는 중 삭제돼도 완성본으로 반환하지 않는다. |
| F1-A06 | ReviewUnit이 0개인 V2에서 파일을 만든다. Compute가 이를 받는지는 실행해 기록한다. |
| F1-A07 | 같은 Revision을 다시 만들면 byte와 hash가 같다. |
| F1-A08 | record 전체를 한 번에 적재하지 않는다. import boundary test와 기존 정규화 vector가 통과한다. |

Core의 입력 조립과 byte를 비교하는 것은 선택이다. Core에서 만든 분석 Run이 없어 이어받을 artifact가 없다.

## 선행 작업

F1(1·2는 F1 구현에서 처리했다):

1. canonical JSON 함수는 [tradingrecord의 internal](../../internal/modules/tradingrecord/normalization/internal/domain/result_canonical.go)에
   있어 analysis가 쓸 수 없다. 동작을 바꾸지 않고 기술 package로 옮긴다. IANA 이름 검증
   ([timezone](../../internal/platform/ianazone/ianazone.go))도 같은 처리가 필요하다.
2. Record의 Revision 조회 공개 contract를 새로 만든다.
3. **V2 선택 활성화는 필요 없다.** 격리 test가 `resultVersionPin`을 V2로 지정해 Revision을 만든다.

분석 접수 활성화 전(F1 뒤):

- V2 선택을 켠다. 지금 켜지 않으면 신규 Revision은 V1이라 접수가 `422 ANALYTICS_INPUT_UNAVAILABLE`이다. 켜기 전에
  [켜기 전 확인 목록](normalization-worker/result-v2-supplement.md#v2-선택을-켜는-방법)을 확인하고
  [남은 참조 검사](../../engineering/NORMALIZATION_RESULT_SIZE_VERIFICATION.md#남은-검사)를 판단한다. 권장 시점은 Go 정규화
  접수를 운영에서 켤 때다. 그러면 분석하려고 원본을 다시 올려야 하는 V1 Revision이 Go에서 생기지 않는다.
- Session·Book·Account 삭제의 분석 집계·중단·정리를 함께 연결한다. 발송한 적 없는 Run은
  [격리 구현](../../engineering/ANALYSIS_RUN_DELETION_VERIFICATION.md)했고, Worker가 진행시킨 Run의 정리는 Worker와 함께 만든다.

## 사용자 결정이 필요한 질문

1. 미커밋 ADR-102 작업본이 채택할 결정인가? 주요 선택은 실행 동일성에 Revision ID 포함, 실패 뒤 새 key로 새 Run,
   최신 Revision의 분석만 최신 포인터, `timezoneDatabaseVersion` 생략 허용, 접수부터 Compute job 생성까지 1시간,
   공개 실패 코드 10개 추가, V2 선행이다.
2. 병합 전에 `versionSetHash` 규칙(D2)과 `ownerScope` 표현(D3)을 더할까? 권장: 더한다.
3. F1을 먼저 구현할까, ADR-102 병합 뒤 접수 저장까지 묶을까? 권장: F1 먼저. F1은 D1~D4를 기다리지 않는다.
4. V2 선택을 Go 정규화 접수의 운영 활성화와 함께 켤까? 권장: 함께 켠다.
5. 기존 V1 Revision은 재업로드 안내로 충분한가? 운영 DB에 분석해야 할 V1 자료가 있는지는 확인하지 않았다.

## F1 다음 순서

D1~D4 채택 → 접수 Tx와 Run·Dispatch 저장, 삭제 연동 → 입력 artifact 저장·grant와 준비 Worker([설계 문서](analysis-worker/preparation-deadline-and-leases.md#구현-후속-단위)) → Compute 제출·poll →
결과 검증·발행·ACK → 상태·목록 HTTP와 Core 중계 → 결과 조회(D10).
