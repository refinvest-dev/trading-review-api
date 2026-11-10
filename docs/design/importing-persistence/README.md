# Import 저장 Port·SQL·Receipt 계약안

상태: **구현 전 상세 계약 후보**. Go package/interface·SQL/DDL·실제 DB 적용이나 SQL 실행 증거가 아니다.
기준: Go `9497079b3b45047349bb5a3ba397804d0dfe1f2d`, Core `d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1`, Context `7c7d6fbee0334e599bd72189a2f65c492e4064f3`.
[저장 경계](../importing-storage/README.md)와 [Worker 실행 카드](../normalization-worker/README.md)의 원칙을
메서드·입출력·CAS·원자 단위·실패 의미로 연결한다. Context
[Persistence](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_PERSISTENCE.md)·[Lifecycle](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_DATA_LIFECYCLE.md)가 우선한다.

## 읽기 순서

1. 이 문서: 소비자별 Port·반환/오류·Tx binding 규칙.
2. [Session·조회·접수](session-and-admission.md): P01~P05·일반 Update·read snapshot·멱등/Admission.
3. [Dispatch·복구](dispatch-and-recovery.md): P06~P09·claim·receipt·UNKNOWN·grant update·counter/clock.
4. [Stage·발행·ACK](stage-publication-and-ack.md): P10~P14·batch fencing·verified checkpoint·publication/ACK.
5. [SQL·잠금·수용](sql-locks-and-acceptance.md): 실제 index/제약·전체 lock graph·DB 의미와 새 미실행 계획.

Port ID P01~P14는 문서 내 능력 추적 ID다. 한 행을 하나의 package/interface/table로 생성하라는 지시가 아니다.
모두 TradingRecord 내부의 consumer 소유 outbound port 후보이며 모듈 공개 contract에 Aggregate/row/pgx.Tx를 노출하지 않는다.
Analysis/Workflow는 공개 Revision/lifecycle capability만 사용한다. [ADR-0001](../../adr/0001-transaction-bound-capabilities.md)에 따라
module.go/조립 bridge만 기술 scope를 bind하고 application은 작은 business 능력을 받는다. Tx lookup·giant UoW·BaseRepository는 없다.

## 반환값과 오류

| 상황 | 계약 |
|---|---|
| Query 단건 부재 | 값+typed not-found error. foreign/삭제/운영 오류의 외부 표현은 application/inbound mapping |
| due queue 없음 | `Claim, found=false, err=nil` 허용. bool은 작업 존재 여부만 의미 |
| 신규 저장·조건부 갱신 성공 | 유효 ID/version·exact binding을 가진 작은 receipt. nil error면 해당 원자 단위가 준비됨 |
| 동일 logical publication 재요청 | Existing receipt·기존 Revision ID와 full identity 확인. 단순 bool 성공/다른 latest 대체 금지 |
| 사전 조건 불충족 | consumer별 typed 오류. 아무 DML 없이 거절 가능하나 상위 callback의 오류 전파 규칙 유지 |
| 부분 DML 뒤 실패/CAS 0건 | 반드시 error를 callback까지 전파해 전체 rollback. Reject/false/정상 receipt로 삼키지 않음 |
| commit UNKNOWN | receipt는 provisional. 원 key/권위 fence·영속 결과로 committed/abort/unresolved 복구 |

`ConditionChanged`, `LeaseLost`, `IdentityConflict`, `CorruptStoredState` 등은 필요한 consumer의 의미 후보다.
큰 공통 error enum/HTTP code로 고정하지 않는다. adapter는 driver/SDK를 safe Port 의미로 변환한다.
`errors.Is/As`와 `%w`는 안전한 내부 원인 분류에만 사용하고 raw driver를 public sentinel과 Join/Wrap해 모듈 경계로 넘기지 않는다.
SQL/인자/토큰/원 payload는 제한된 기술 진단 경계에서 처리하며 공개 메시지/log로 직렬화하지 않는다. Domain 입력 오류와 Restore/DB 손상, Store 오류와 API response DTO를 구분한다.
0 rows의 세부 원인을 증명하지 못하면 condition mismatch로 유지한다. 현재 권한 아래 필요 시 새 Tx에서 분류하며 추측한 404/409를 반환하지 않는다.

```go
// 설명용 fragment. import·ID/모델·receipt 정의는 생략했고 실제 compile 검증 대상이 아니다.
type SessionStore interface {
    LoadByID(context.Context, OwnerID, SessionID) (*ImportSession, error)
    Insert(context.Context, *ImportSession) (StoredSession, error)
    Update(context.Context, *ImportSession, ExpectedSession) (StoredSession, error)
}

type ReadyClaimer interface {
    ClaimNext(context.Context, ClaimRequest) (ReadyClaim, bool, error)
}
```

이는 각 consumer가 필요한 부분만 선언할 수 있는 메서드 집합이다. Load만 필요한 코드에 Insert/Update를 강제하지 않는다.
Save/upsert·범용 SaveAll을 만들지 않고, 실제 요구가 없는 ByName·FindAll도 추가하지 않는다.
`ExpectedSession`은 version과 해당 연산의 head/generation 등 명시 조건이며 DB scope/현재 권한 증명이 아니다.
claim/receipt의 ID·nonce·version은 private 검증/현재 DB CAS로 확인한다. struct를 보유했다는 사실만으로 권한이 되지 않는다.

## 모델과 소유권

command Load는 최대 두 Artifact·필요 current Run만 row→Snapshot→Restore로 조립한다. Query는 View이며 Aggregate를 재사용하지 않는다.
신규 New/기존 Restore·private validate·업무 전이·저장 검증은 분리하고 adapter가 Aggregate의 version/private field를 임의 mutation하지 않는다.
StoredSession의 n+1은 callback 안 provisional이며 commit 뒤 새 조회/복원과 구분한다. Tx 실패 뒤 동일 mutable Aggregate를 재사용하지 않는다.
새 Aggregate Snowflake 정책으로 기존 bigint/UUID·FK·Compute opaque ID·key/hash를 변환하지 않는다.
원 input/VersionSet/result pair·source generation·policy/clock·legacy nullable pin을 current/default로 보정하지 않는다.

다음 문서의 SQL은 **검토용 shape/predicate**다. 실제 실행 문장·target schema/history·query plan은 검증 전이며
형식상 SQL이 있다는 이유로 migration·성능·전체 lock 안전이 확정된 것은 아니다.
