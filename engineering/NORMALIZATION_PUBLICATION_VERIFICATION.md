# Normalization Ledger 원자 발행·ACK 격리 구현 검증

[Go Normalization Worker 인수 설계](../docs/design/normalization-worker/go-takeover-plan.md)의 S5다.
[S4](NORMALIZATION_RESULT_VERIFICATION.md)의 검증을 통과한 stage를 Ledger Revision으로 발행하고, 같은 transaction에
남긴 ACK를 별도 tick이 Compute에 전달한다. **Worker Main 모드와 설정 key는 없고 실제 Compute를 호출한 적이 없다.**

대조 기준: Context `0054ec2`, Core `fca3440`, Compute `a1c3e52`.

## 구현

| 위치 | 내용 |
|---|---|
| [`application/normalization`](../internal/modules/tradingrecord/internal/application/normalization/publish.go) | 수신 tick이 재검증에 이어 발행한다. 삭제된 scope의 결과 폐기 |
| [`postgres/normalization`](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/normalization/publication.go) | 발행 SQL과 [ACK outbox](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/normalization/acknowledgement.go) |
| [ACK use case](../internal/modules/tradingrecord/internal/application/normalization/acknowledge.go)·[client](../internal/modules/tradingrecord/internal/adapter/outbound/compute/normalization/ack.go) | 선점 → Tx 밖 전달 → lease 조건부 기록 |
| [`NewNormalizationAcknowledger`](../internal/modules/tradingrecord/normalization_ack.go) | ACK tick 하나를 조립하는 공개 API |

Go가 추가하는 table이나 column은 없다. Core의 Ledger table, `trading_normalization_ack_dispatches`, 전환 잠금을 쓴다.
record 행은 [ADR-101](https://github.com/refinvest-dev/context/blob/1d8b8d7ea38422a643e088dd65a8f45d78e5622e/docs/DECISIONS.md#adr-101--canonical-record-rows-per-source-evidence)에 따라 evidence별로 저장하므로 **Core V22가 먼저 적용돼 있어야 한다.**
V22가 없으면 membership의 `source_evidence_snapshot_id` 열이 없어 발행이 실패하고, V22가 적용된 DB에서는 이 변경 전의 Go가
발행하지 못한다. 전환은 Core의 PAUSE 안에서 Core와 함께 한다.

## 발행 transaction

1. 전환 공유 잠금을 잡고 PAUSE를 읽는다.
2. Account(share) → Book(update) → Session → Run을 확인한다. Book을 변경 잠금으로 잡아 Revision 번호를 하나씩 부여한다.
3. dispatch 행을 잠그고 만료 전 lease를 확인한다.
4. 원본 두 행을 잠그고 아직 다시 읽을 수 있는지 확인한다.
5. Revision, 근거, record, review unit, allocation을 staging에서 SQL로 만든다. 큰 목록은 process에 올리지 않는다.
6. Session `ACCEPTED`, 원본 보존 7일, Book 최신 pointer, Run·attempt·dispatch `PUBLISHED`, ACK `PENDING`, audit를 쓰고
   stage를 지운다.

어느 단계가 실패해도 전부 rollback된다. 같은 Book의 같은 근거, 또는 같은 근거에 묶인 같은 record 식별자가 다른 내용을
가지면 `RESULT_ITEM_CONFLICT`로 Session을 실패시킨다. 다른 Session의 같은 거래는 근거가 달라 별도 행이다. commit 결과를 알 수 없으면 다음 claim이 판단한다. 발행된 dispatch는
다시 선점되지 않는다.

| 상황 | 저장 |
|---|---|
| PAUSE | stage `VALIDATED`, `NORMALIZATION_TRANSITION_PAUSED`. PAUSE 동안에는 다시 선점하지 않는다 |
| 원본 만료 | 발행하지 않고 `SOURCE_ARTIFACT_EXPIRED`로 5초 뒤 재확인. 만료 처리가 deletion generation을 올리면 폐기한다 |
| 삭제로 scope가 닫힘 | `OBSOLETE`와 ACK `DISCARDED_STALE`. descriptor가 없으면 Compute에서 읽고, 읽을 수 없으면 ACK 없이 닫는다 |
| 그 밖에 scope가 닫힘 | `OBSOLETE`, ACK 없음 |

## ACK

- key는 `runId:jobId:payloadId:disposition`의 SHA-256이고 기록 시각은 행의 `created_at`이다. 재전송의 key와 body가 같다.
- `204`는 `ACKNOWLEDGED`, `409`는 `RESULT_HASH_MISMATCH`, `404`는 `RESULT_NOT_AVAILABLE`, `400`·`401`·`403`·`422`는
  `INTERNAL_ERROR`로 끝낸다. 그 밖은 Run에 고정한 retry policy와 payload 만료 안에서 다시 보낸다.
- ACK 실패는 발행을 되돌리거나 반복하지 않는다. PAUSE는 ACK를 막지 않는다.
- 삭제 Worker는 `PENDING` ACK 행을 남기므로 primary 삭제 뒤에도 전달할 수 있다.

## Core와 다른 점

| 항목 | 이 구현 | 이유와 남은 것 |
|---|---|---|
| 발행 전 재검증 | 검증과 발행을 한 claim에서 하고, 보류 뒤에는 처음부터 다시 검증한다 | Core와 같다. 발행 transaction 안에서 count·참조를 다시 세지는 않는다. stage 쓰기는 lease 소유자만 한다 |
| 이미 `ACCEPTED`인 Session의 같은 내용 확인 | 없다 | 발행된 dispatch는 선점 대상이 아니다. Core가 같은 DB에서 함께 동작하지 않는 것이 전제다(S6) |
| manifest의 `artifactCoverages`·`capability` | staging 행을 정본 순서로 모아 저장한다 | 검증이 manifest와 행의 일치를 확인한 뒤다 |
| PAUSE 중 선점 | 검증된 stage는 선점하지 않는다 | 재검증 반복과 결과 시도 횟수 소비를 막는다 |

## 증적

[PostgreSQL 통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_publish_test.go)
(test용 TLS Compute, Core V5·V9·V22의 Ledger·ACK table):

- 전체 Revision의 발행, 저장한 manifest의 hash 재계산, pointer·상태·원본 보존 기한, 재선점 없음.
- allocation insert를 실패시킨 rollback과 재시도, 기존 근거와의 충돌, 같은 근거에 묶인 record 행과의 충돌.
- 같은 Book의 [두 번째 Session](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_overlap_test.go):
  겹치지 않는 거래, 겹치는 거래, 수수료만 다른 거래 모두 `ACCEPTED`와 Revision 2개. 각 Revision은 자기 Session의 근거만
  가리키고 저장 행으로 `ledgerContentHash`가 다시 계산된다. payload는 Compute serializer의 출력이다.
- PAUSE 보류와 해제 뒤 발행, 원본 만료 보류.
- download 전·검증 후 삭제의 `DISCARDED_STALE`, descriptor 조회 실패의 재시도와 ACK 없는 종료.
- ACK 재전송의 같은 key·body, 거절·예산 소진에서 Revision 유지.

2026-12-18 로컬 Windows(Go 1.27.4, 임시 PostgreSQL 17) 결과:

- gofmt와 `go vet ./...`, import boundary test, 문서 링크 검사 통과. `tradingrecord`는 `GOOS=linux go vet`도 통과했다.
- 전체 `go test -count=1`은 package 묶음 다섯 개로 나눠 병렬 실행했다. 8건이 실패했다: Main·listener 실행 test 4건,
  `bookdeletion`의 fixture 준비·DB identity 확인 2건과 Worker 완료 대기 2건. 모두 이번 변경이 지나지 않는 경로다.
- 실패한 test를 다시 실행했다. `TestRawArtifactWorkerMainCompletesAndResumes`는 한 번 더 listener 오류
  (`10014`)로 실패한 뒤 다음 실행에서 통과했고, 나머지는 첫 재실행에서 통과했다.
- `-race`는 로컬에서 test binary가 시작하지 못해(`0xc0000139`) **미실행**이다. CI 결과로 확인한다.

2026-12-19 ADR-101 적용 뒤 로컬 Windows(Go 1.27.4, 임시 PostgreSQL 17) 결과:

- gofmt(LF 기준), `go vet ./...`, import boundary test, 문서 링크 검사 통과.
- 전체 `go test -count=1`에서 `TestBookDeletionWorkerMainCompletesAndResumes` 한 건이 Worker listener 오류(`10014`)로
  실패했고, 같은 test를 세 번 반복해 모두 통과했다. 나머지는 통과했다. `-race`는 **미실행**이다.

## 확인하지 않은 것

- 실제 Compute와의 요청·응답. ACK 형식과 상태 코드는 Compute·Core source를 읽어 대조했다.
- Go가 발행한 Ledger를 분석·조회 경로가 읽는 것. 같은 table에 Core와 같은 형식으로 쓰는 것까지만 확인했다.
- 큰 결과의 발행 transaction 시간과 lock 대기(NWR-R08). Book 잠금 동안 bulk insert를 한다.
- 삭제 접수와 발행의 동시 실행(NWR-A21의 일부). deletion generation을 직접 바꾼 순차 확인만 했다.
- commit 결과 불명과 직후 crash의 주입(NWR-A22), 외부 성공 직후 crash(A23). 재전송의 동일성만 확인했다.
- 같은 Book에 같은 입력이 이미 발행된 경우는 unique 위반으로 재시도 예산 뒤 `TEMPORARY_DEPENDENCY_FAILURE`가 된다.
- 원본 만료 보류는 만료 처리 Worker가 동작해야 끝난다.
- 끝난 ACK 행의 정리, 남은 staging 정리, Main 모드·drain(S6). Core 정규화 scheduler를 끄기 전에는 켜지 않는다.
