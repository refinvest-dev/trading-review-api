# D14 — 결과 수신·검증·보존·발행·ACK

상태: **설계 결정 문서**(2026-12-25). 코드·migration·설정·Main 연결을 바꾸지 않았고 정책을 채택하지 않는다.
[D13](poll-grant-and-retry.md)의 `RESULT_READY`부터 결과 발행·ACK(AW07~09)와, 발행 결과의 삭제를 다룬다. 결과를 읽는 operation은
[D10](result-reads.md)이다. [AW07~08 후보](results-and-publication.md)·[AW09~10 후보](ack-cleanup-and-shutdown.md)가 다르게 말한 곳은
이 문서를 따른다. 일반 분석만 다루며 재처리의 private R2/A2는 범위 밖이다. 수치는 모두 **측정 전 기본값**이다.

후속(2026-12-25): [U8](../../../engineering/ANALYSIS_RESULT_STORAGE_VERIFICATION.md)을 격리 구현했다. D14-8의 "지금 보류한다"는 그 전의
상태이며, 구현하면서 정한 table·column은 그 기록에 있다.
[U10](../../../engineering/ANALYSIS_RESULT_RECEIPT_VERIFICATION.md)도 격리 구현했다. G9는 `analysis/publication`, G11은 `tradingrecord`의
spool을 공개 contract로 빌리는 것으로 정했다. U10은 stale 결과를 보류만 했다.
[U11](../../../engineering/ANALYSIS_PUBLICATION_VERIFICATION.md)도 격리 구현했다. 응답표에 없던 경우의 처리는 그 기록에 있다.
[U12](../../../engineering/ANALYSIS_PIPELINE_VERIFICATION.md)가 Worker에 연결하고 실제 Compute와 큰 결과로 확인했다.
[ADR-107](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_REVIEW_ANALYSIS_RESULT_SIZE_POLICY.md)에 따라 검증 대상을 [결과 V2](../../../engineering/ANALYSIS_RESULT_V2_VERIFICATION.md)로 바꿨다(2026-12-26). 지원하지 않는 version 쌍은 `RESULT_SCHEMA_UNSUPPORTED`다.

대조한 source는 D13과 같다(Go `e467cf0`, Context `3106d56`, Compute `f7f6332`). 읽었고 실행하지 않았다.

## 정해진 것과 정할 것

| 구분 | 내용 | 출처 |
|---|---|---|
| 정해짐 | 단일 resource, identity encoding, byte 상한, size·SHA를 parse 전에 확인, private spool, 검증 순서 10단계, 여섯 section과 hash | [Delivery](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_ANALYTICS_RESULT_DELIVERY.md), [Integrity](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_ANALYTICS_RESULT_INTEGRITY.md) |
| 정해짐 | 발행 commit 뒤에만 `PERSISTED`, 낡은 attempt·generation은 `DISCARDED_STALE`, ACK 재전송은 같은 값 | [Job Protocol](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md) |
| 정해짐 | 검증한 원본 payload를 보존. 상한은 Revision 수명, Book·Session·Account 삭제에서 지우고 부재 확인, Raw-only는 유지. 물리 배치·암호화·색인은 Go가 정함 | [ADR-106](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_REVIEW_ANALYSIS_RESULT_READ_POLICY.md#결과의-원천과-보존) |
| 정해짐 | 최신 포인터의 갱신 조건과 가리키던 Run이 삭제될 때의 대체 | [ADR-102 최신 분석 포인터](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md#최신-분석-포인터) |
| 정할 것(이 문서) | 저장 배치, 단계·claim, 발행 Tx, pointer의 모듈 경계, ACK, 삭제 확장, 단위 | 아래 |

## D14-1 보존 배치

**권장: 모두 PostgreSQL에 둔다.** 원본 byte는 조각(chunk) row로, 조회에 쓰는 값은 그 원본에서 만든 색인 row로 저장한다.

| 후보 | 이점 | 비용 | 판단 |
|---|---|---|---|
| Go 소유 파일 root에 암호화 파일(D8 방식) | DB 크기·WAL이 작다 | 결과는 **다시 만들 수 없다**(Compute가 지운다). 파일과 DB의 backup·restore 정합, orphan 정리, 두 저장소의 삭제 부재 확인이 필요하다 | 보류 |
| DB chunk + 색인 row | backup 한 곳, 발행·삭제가 Tx로 원자적, API는 DB만 읽는다 | 결과당 최대 100 MiB의 DB 크기와 WAL | **권장** |

입력 파일은 다시 만들 수 있어 파일에 두었지만 결과는 그렇지 않다. [크기 측정](../../../engineering/ANALYSIS_WORKER_VERIFICATION.md)의 최대 발행
payload는 51.7 MB다. 암호화는 발행 Revision row와 같이 DB의 at-rest 암호화에 맡긴다(등급 `TradingAnalysisResult`의 저장·전송 암호화는
운영 gate다). 애플리케이션 암호화가 필요하다고 판단되면 chunk에 D8의 per-file DEK를 적용할 수 있고 조회 색인은 평문으로 남는다.

`migrations/analysis/0012`의 후보 table이다. 모두 `run_id`로 지울 수 있다.

| table | 내용 |
|---|---|
| `trading_analysis_results` | Run당 하나. `result_id`(Snowflake), 상태 `STAGING`·`SEALED`·`PUBLISHED`, staging claim epoch, payload ID·byte size·transport SHA, `result_hash`·`evidence_hash`, counts·section digests·schema/hash version, `published_at` |
| `trading_analysis_result_chunks` | `(run_id, ordinal)`, 원본 byte 1 MiB 조각 |
| `trading_analysis_result_metrics` | `(run_id, metric_id)`, 공개 투영 JSON(Run의 `resultHash` 외 값, `values` 포함) |
| `trading_analysis_result_memberships` | `(run_id, membership_id)`, 정렬 key, `metric_id`, `role`, `review_unit_id`, `exclusion_reason` |
| `trading_analysis_result_units` | `(run_id, review_unit_id)`, 정렬 key, `outcomeClassifications`가 가리키는지 여부 |
| `trading_analysis_result_pairs` | 후속([`0015`](../../../migrations/analysis/0015_result_pairs.sql)). `(run_id, ordinal)`, 노출 변화 Metric의 공개 pair JSON([격리 구현](../../../engineering/ANALYSIS_PAIR_READ_VERIFICATION.md)) |

- 원 `scalarInputs`·`relationIds`·`membershipIds`·`metricHash`·`observations`·`relations`는 원본 chunk에 보존하고 이 차수에서 색인하지 않는다.
- **정렬 key**는 ID를 UTF-16BE로 encode한 `bytea`다. 계약의 정렬(UTF-16 code unit)은 PostgreSQL `C` collation(UTF-8 byte 순)과 보충 평면
  문자에서 다르다. `bytea` 비교가 계약 순서와 같다.
- 색인 row는 원본에서 만든 파생이며 값을 보정·재계산하지 않는다.
- 조회는 **Run이 `COMPLETED`인 결과만** 읽는다. 발행 전 row는 최종 table에 있지만 보이지 않는다.

## D14-2 단계

`RESULT_READY` 한 건을 결과 claim이 잡는다. 정규화 [`Receiver`](../../../internal/modules/tradingrecord/normalization/internal/application/receive.go)의
흐름을 따르되 Domain code는 공유하지 않는다.

| 순서 | 위치 | 일 |
|---|---|---|
| 1 | queue-only Tx | `RESULT_READY` claim. lease 15분(`RESULT_LEASE`), 작업 기한은 lease의 90%. 갱신하지 않음 |
| 2 | parent-first Tx | Run `RUNNING`, claim, 삭제 확인. 닫혔으면 [stale](#d14-6-ack) |
| 3 | Tx 밖 | `GET .../result` descriptor와 [D14-3](#d14-3-descriptor-확인과-다운로드) 확인 |
| 4 | Tx 밖 | payload를 private spool(`WORKSPACE_ROOT`)에 받고 size·SHA 확인 |
| 5 | Tx 밖 + 짧은 Tx | strict parse·[검증](#d14-4-검증). 원본 chunk와 색인 row를 bounded batch로 staging |
| 6 | 짧은 Tx | stage를 `SEALED`로 표시 |
| 7 | parent-first Tx | [발행](#d14-5-발행-tx) |
| 8 | 별도 claim | [ACK](#d14-6-ack) |

- **모든 staging batch는 parent-first Tx**에서 삭제 상태와 현재 lease를 확인한다. 삭제 접수 뒤의 batch는 아무것도 쓰지 않으므로 삭제 정리 뒤에
  row가 되살아나지 않는다.
- 새 claim은 `SEALED`가 아닌 앞 stage를 지우고 다시 만든다. `SEALED` stage는 **그대로 발행에 쓴다.** 이때 descriptor·payload를 다시 요청하지 않으므로
  Compute 보존(terminal+24시간)이 지나도 발행할 수 있다.
- 발행 Tx는 stage를 복사하지 않는다. 큰 결과를 Book lock 아래에서 옮기지 않기 위해서다.

## D14-3 descriptor 확인과 다운로드

한 byte도 받기 전에 비교한다.

| 비교 | 어긋나면 |
|---|---|
| `jobId`·`coreLogicalJobId`·`coreAnalysisRunId`, input hash/spec, config hash | `INTERNAL_ERROR` + incident |
| `targetVersionSet` | `RESULT_VERSION_PIN_MISMATCH` |
| `attemptToken`·`deletionGeneration` | 현재 값이 아니면 stale([D14-6](#d14-6-ack)). 발행하지 않음 |
| `payloadId`·`resultHash` | D13이 저장한 terminal 값과 다르면 `INTERNAL_ERROR` + incident |
| result schema/hash version, delivery policy, media type, encoding | `RESULT_SCHEMA_UNSUPPORTED`, `RESULT_VERSION_PIN_MISMATCH`, `RESULT_CONTENT_ENCODING_UNSUPPORTED` |
| `byteSize` > create 때 고정한 `maxPayloadBytes` | `RESULT_PAYLOAD_LIMIT_EXCEEDED` |
| `expiresAt` 경과(sealed stage 없음) | `RESULT_PAYLOAD_EXPIRED` |

`maxPayloadBytes`(G2)는 create 때 Dispatch에 고정한 값을 따른다. 설정을 낮춰도 진행 중인 Run의 상한은 바꾸지 않는다.

다운로드:

- 실제 byte를 세고 상한 초과에서 중단한다. `Content-Length`는 믿지 않는다.
- 길이·SHA 불일치는 같은 payload를 **한 번 더** 끝까지 읽고, 또 틀리면 `RESULT_PAYLOAD_LENGTH_MISMATCH`/`RESULT_TRANSPORT_HASH_MISMATCH`로 닫는다(claim을 넘어 기억).
- 중단·일시 오류는 backoff 뒤 다시 claim한다. 횟수 상한 없이 `expiresAt`까지이고 그 뒤 `RESULT_PAYLOAD_EXPIRED`다.
- download timeout은 호출 하나의 `REQUEST_TIMEOUT`(20초)과 분리한 설정이어야 한다(51.7 MB 실측이 근거).
- spool은 검증·staging 뒤나 실패 때 지운다. crash로 남은 것은 기존 workspace 정리가 24시간 안에 지운다.

## D14-4 검증

계약의 순서를 그대로 쓴다. 실패는 발행 없이 Run `FAILED`(`retryable: false`)이고 ACK를 보내지 않는다. 받은 count·hash를 고쳐 쓰지 않는다.

| 단계 | 내용 | code |
|---|---|---|
| 3 | 중복 key·안전하지 않은 정수·비정규 decimal/rational·정렬 위반을 거절하는 strict parse, 여섯 section과 version pin | `RESULT_PAYLOAD_PARSE_FAILED`, `RESULT_SCHEMA_UNSUPPORTED` |
| 4 | payload의 identity·counts·hash = descriptor | `RESULT_COUNT_MISMATCH`, `RESULT_HASH_MISMATCH` |
| 5 | `metricHash` 셋 재계산 | `RESULT_SECTION_HASH_MISMATCH` |
| 6 | 실제 배열 길이 = counts, `metricCount` 3, `findings` 빈 배열 | `RESULT_COUNT_MISMATCH` |
| 7 | 모든 ReviewUnit·allocation·record·source 참조가 고정 Revision에 있음. 중복 item identity 거절 | `EVIDENCE_REFERENCE_INVALID`, `RESULT_ITEM_CONFLICT` |
| 8~9 | 여섯 section digest·`evidenceHash`, manifest와 `resultHash` 재구성 | `RESULT_SECTION_HASH_MISMATCH`, `RESULT_HASH_MISMATCH` |

- section hash는 배열이 이미 정렬돼 있음을 확인하며 item의 canonical byte를 순서대로 hasher에 넣는다. payload 전체를 heap에 올리지 않는다.
  Metric 하나는 `metricHash`를 위해 통째로 필요하므로 가장 큰 Metric의 메모리를 측정한다.
- 참조 확인의 ID 집합은 F1이 쓰는 Record 공개 contract [`analyticsrevision`](../../../internal/modules/tradingrecord/contract/analyticsrevision/revision.go)을
  page로 읽어 만든다. allocation ID는 그 manifest에서 얻는다. 읽는 중 삭제·비활성이면 stale 처리다.
- 고정 vector(`fixtures/trading-analytics/result-integrity-v2.json`)를 testdata로 가져와 production code가 모든 digest를 재현해야 한다.
  canonical JSON은 `platform`의 기존 함수를 쓴다.

## D14-5 발행 Tx

Account → Book(**배타 잠금**) → Session → Run → Dispatch 순서다. 나중에 Book 잠금을 올리지 않도록 처음부터 배타로 잡는다.

1. 상위 활성·삭제 상태, Run `RUNNING`·version, Dispatch `RESULT_READY`·claim, Revision pin, `SEALED` stage의 epoch·result hash를 확인한다.
2. `published_at`(DB 시각)을 정하고 결과를 `PUBLISHED`로 바꾼다.
3. Run `COMPLETED`·`TERMINAL`, `completed_at`은 `published_at`과 같다(Review의 `createdAt`, ADR-106).
4. [최신 포인터](#d14-7-최신-포인터)를 조건에 맞으면 바꾼다.
5. Dispatch `PUBLISHED`, ACK outbox에 `PERSISTED`(`persistedAt` = 같은 시각)를 넣는다.

- 하나라도 실패하면 전부 rollback하고 stage는 남는다.
- commit 결과를 모르면 상태를 다시 읽는다. Run `COMPLETED`면 발행된 것이다. 두 번 발행하지 않는다.
- `COMPLETED` 전이는 Domain `Run`에 새로 더한다. `FAILED`·`COMPLETED`는 다시 바꾸지 않는다.

## D14-6 ACK

발행(또는 stale 판정)과 같은 Tx에서 만든 고정 값만 보낸다. 별도 claim·lease(1분)로 Tx 밖에서 전송한다.

| 응답 | 저장 |
|---|---|
| `204` | `ACKED` |
| `404`·`410`이고 descriptor `expiresAt` 뒤 | `EXPIRED`(`ACK_RESOURCE_EXPIRED`)로 닫음. 다시 발행하지 않음 |
| `404`(만료 전), 모든 `409` | `HELD` + incident. 삭제 중인 Run의 `409`는 삭제 정리가 row를 지운다 |
| 그 밖 | backoff(`min(5s·2^n, 5m)`)로 같은 body·같은 key 재전송 |

- `DISCARDED_STALE`: descriptor의 `deletionGeneration`이 Run의 실행 fence보다 낮으면 `staleReason=DELETED_GENERATION`, `currentDeletionGeneration=1`.
  token이 다르면 `STALE_ATTEMPT`와 `currentAttemptToken`. 낡은 byte는 받지 않아도 된다. D13이 attempt를 맞춰 두므로 `STALE_ATTEMPT`는 방어 경로다.
- 삭제로 낡은 결과는 [runtime 삭제](preparation-deadline-and-leases.md#삭제-연동u4)가 payload를 지운다. ACK는 최선 노력이고 삭제 완료의 조건이 아니다.
- ACK 상태는 Run의 공개 상태·조회와 무관하다.

## D14-7 최신 포인터

`trading_books`는 Record 소유이고 Run은 Analysis 소유다. 서로의 table을 직접 읽거나 쓰지 않는다.

- `migrations/tradingrecord/0012`(후보): `trading_books.latest_analysis_run_id bigint`(Analysis table로의 FK는 두지 않는다). Core schema와 Go에 아직 없는 column이다.
- Record 공개 capability(Tx-bound): 발행 Tx에서 Book을 배타로 잠그며 `latestRevisionId`·현재 포인터를 돌려주고, 포인터를 쓴다.
- Analysis가 판단한다: `publishAsLatest`, 분석 Revision = `latestRevisionId`, 포인터 없음·다른 Revision의 Run·같은 Revision의 먼저 접수된 Run.
  포인터가 가리키는 Run의 Revision·접수 시각은 Analysis 자신의 table에서 읽는다. 접수 시각이 같으면 Run ID로 정한다.
- 조건을 만족하지 않아도 Run은 `COMPLETED`다.
- Book 조회 응답에 `latestAnalysisRunId`를 싣는 일은 Book 조회 operation의 범위다. [C8](#context에서-먼저-정할-것).

### 삭제 때의 대체

Run 행은 Record의 `PRIMARY_DATA` Tx 안에서 Revision보다 **먼저** 지워지고, Session 삭제는 그 뒤 `latestRevisionId`를 남은 Revision으로 옮긴다
([Run 삭제 기록](../../../engineering/ANALYSIS_RUN_DELETION_VERIFICATION.md)). "현재 `latestRevisionId`"로 대체를 고르려면 순서가 필요하다.

1. Run·결과 정리(지금의 호출). 포인터가 지우는 Run을 가리키면 Record에 비우게 한다.
2. Record가 `latestRevisionId`를 옮긴다.
3. **같은 Tx에서** Analysis에 다시 물어(`publishAsLatest`, `COMPLETED`, 새 `latestRevisionId`, 가장 나중 접수) 있으면 쓰고 없으면 null.

3은 지우기 전에 포인터가 삭제 대상 Run을 가리켰던 Book에만 한다. ADR-102가 정한 것은 "가리키던 Run이 삭제되면"이다. Book·Account
삭제는 `latestRevisionId`를 비우는 곳에서 포인터도 비운다.

## D14-8 삭제 확장 — 발행보다 먼저

지금 `COMPLETED` Run이 있는 삭제는 보류한다. **결과를 쓰는 code가 들어가기 전에** 삭제가 다음을 지우고 부재를 확인해야 한다
([D9의 조건](preparation-deadline-and-leases.md#삭제-연동u4)).

- 대상: 결과 header·chunk·metric·membership·unit row(staging 포함), ACK outbox, 기존 Run·Dispatch·identity.
- `COMPLETED` Run도 "보낸 Run"이다. Compute runtime 삭제의 `ABSENT` 뒤에 지운다.
- 부재 확인은 row가 남지 않았음과 포인터가 지운 Run을 가리키지 않음이다.
- Raw-only 삭제는 결과를 지우지 않는다.
- 큰 결과의 삭제 시간이 `PRIMARY_DATA` Tx의 한도 안인지 측정한다. 넘으면 `ABSENT` 뒤 bounded batch로 chunk를 먼저 지우는 단계를 더한다.

## 실패 mapping

| 조건 | 결과 |
|---|---|
| D14-3·D14-4의 검증 실패 | `FAILED`, 표의 code, `retryable: false`, ACK 없음 |
| payload 만료(sealed stage 없음), 만료 전 `404`가 만료까지 지속 | `FAILED` `RESULT_PAYLOAD_EXPIRED`, `false` |
| DB·spool·네트워크의 일시 오류 | 상태를 바꾸지 않고 backoff. attempt를 쓰지 않음 |
| 삭제·비활성 | `FAILED`를 쓰지 않음. `OBSOLETE`, 가능하면 `DISCARDED_STALE` |

code는 모두 [공개 enum](../../../internal/modules/analysis/internal/domain/failure_codes.go)에 있다. 새 code는 없다.

## Context에서 먼저 정할 것

| ID | 질문 | 왜 | 정하기 전 |
|---|---|---|---|
| C7 | [D13의 질문](poll-grant-and-retry.md#context에서-먼저-정할-것)과 같음. ACK 이전에 원인 불명으로 멈춘 결과를 포함 | 상태 표에 없음 | 보류 |
| C8 | Book 조회 응답의 `latestAnalysisRunId`를 어느 operation·시점부터 싣는가 | ADR-102는 포인터의 갱신을, ADR-083·086의 Book metadata 조회는 pointer 없는 범위를 정했다. 공개 schema의 field는 optional이다 | 저장만 하고 응답을 바꾸지 않는다 |

## Go 내부 질문

| ID | 질문 |
|---|---|
| G9 | 수신·발행·ACK package 이름(`publication` 후보)과 ADR-0008 목록 갱신 |
| G10 | chunk 크기·batch 크기·`RESULT_LEASE`·download timeout의 실측 |
| G11 | 결과 spool adapter를 `tradingrecord` internal port에서 `platform`의 기술 package로 옮길지, Analysis가 따로 둘지 |

## 구현 후속 단위

| 단위 | 범위 | 선행 |
|---|---|---|
| **U8** 결과 저장과 삭제 | `analysis/0012`, `tradingrecord/0012`, 삭제의 결과·ACK·포인터 정리와 부재 확인, `COMPLETED` 보류 해제 | U4. 발행 code 없음(SQL로 만든 결과로 test) |
| **U9** 완료 Run의 공개 표현 | 상태·목록·접수 replay 응답에 `resultId`·`resultHash`·`evidenceHash`·`completedAt`([D10-6](result-reads.md#d10-6-완료-run의-상태목록-표현)) | U8 |
| **U10** 수신·검증·staging | descriptor·download·strict 검증·vector·sealed stage. 발행하지 않음 | U6, U8 |
| **U11** 발행·포인터·ACK | 발행 Tx, `COMPLETED` 전이, Record capability, ACK outbox | U9, U10 |
| **U12** Worker 연결·실제 확인 | 기존 `analysis` Worker 모드에 poll·grant·결과·ACK 단계를 연결, drain, 실제 Compute end-to-end, 크기·시간·메모리 측정 | U7, U11 |

`PUBLISHED`가 생기기 전에 U8·U9가 있어야 한다. 순서를 바꾸면 완료 Run의 삭제가 끝나지 않고 상태·목록이 `500`이 된다.

### 수용 기준 초안

`ARP` = Analysis Result Publication.

| ID | 단위 | 조건 |
|---|---|---|
| ARP-A01 | U8 | 결과가 있는 `COMPLETED` Run의 Session·Book·Account 삭제가 `ABSENT` 뒤 모든 결과 row·ACK를 지우고 `COMPLETED`가 된다. 형제 범위와 Raw-only는 결과를 남긴다 |
| ARP-A02 | U8 | 포인터가 삭제 대상 Run일 때 Session 삭제가 옮긴 `latestRevisionId`의 조건에 맞는 Run(없으면 null)으로 같은 Tx에 바꾼다. 다른 Run을 가리키면 바꾸지 않는다 |
| ARP-A03 | U9 | `COMPLETED` Run의 단건·목록·접수 replay가 네 field를 싣고 공개 schema를 만족한다. 결과가 없는 `COMPLETED`는 `500`이다 |
| ARP-A04 | U10 | 고정 vector의 모든 digest를 production code가 재현하고, 검증 순서의 각 실패가 표의 code가 되며 발행·ACK가 없다 |
| ARP-A05 | U10 | 상한 초과·길이·SHA 불일치·중단·만료·encoding의 처리. parse 전에 SHA를 확인하고 spool이 남지 않는다 |
| ARP-A06 | U10 | staging 중 삭제의 두 순서 모두 row가 남지 않는다. crash 뒤 재claim이 같은 결과를 만들고, `SEALED` stage는 Compute 없이 발행에 쓰인다 |
| ARP-A07 | U11 | 발행 Tx의 각 문장 실패·commit 응답 유실에서 결과·Run·포인터·ACK가 전부 있거나 전부 없고 두 번 발행하지 않는다 |
| ARP-A08 | U11 | 발행과 삭제 접수의 두 commit 순서가 일관한다. 삭제가 먼저면 `COMPLETED`가 되지 않는다 |
| ARP-A09 | U11 | 포인터 조건 셋의 각 경우, 같은 Revision의 두 Run이 역순 완료, 발행 중 새 Revision 발행의 경합 |
| ARP-A10 | U11 | ACK 응답표의 각 행, 응답 유실 뒤 같은 body 재전송, `DISCARDED_STALE`의 두 reason |
| ARP-A11 | U12 | 실제 Compute에서 접수→`COMPLETED`→ACK까지 가고 Compute payload가 ACK 뒤 지워진다. 서비스 E2E는 integration에 둔다 |
| ARP-A12 | U12 | 최대 크기 결과의 시간·heap·DB 크기·WAL·삭제 시간을 측정해 기본값을 정한다 |
| ARP-A13 | 전체 | `go vet`, `internal/architecture`, 단위·PostgreSQL test, 문서 링크. 로컬 Windows와 Linux CI를 구분해 기록 |

## 이 문서 밖에 남는 것

결과 조회([D10](result-reads.md)), 재처리의 private A2, legacy Core 결과 인계, DB backup·restore와 at-rest 암호화의 운영 검증, 결과의 별도 보존
기간 정책, Core 중계, Main 선택, 운영 활성화.
