# APC-P01~07 — 조회·Run 저장·접수·입력 고정

상태: [상세 계약](README.md)의 후보. current public API와 versioned read DRAFT는 별도로 매핑하며 새 wire를 채택하지 않는다.

## APC-P01~03 Query

| 능력 | 입력·반환 | 필수 조건 |
|---|---|---|
| RunReader.GetByID/ListByBookID | 검증 owner scope·Run/Book·PageQuery → full RunView/Page | current Record Guard·exact source·4상태 필수값·private 제외 |
| ResultReader.GetReviewByRunID/GetMetricByRunID | RunID·MetricDefinitionID → exact published Review/typed Metric view | 결과/Run/Revision/hash 결속·완전 quality/capability·현재 접근 |
| SelectionReader의 네 Page | result ref·metric/role/reason·page/size → selected IDs·provenance·order/total | unit/membership/allocation/direct 단위 구분·bounded exact source 결합 |

Record exact Unit/Evidence batch는 공개 모듈 contract로 호출한다. Analysis Reader가 Record table을 join하거나 raw selection token을 권한으로 쓰지 않는다.
null classification·Metric unavailable/0·Finding=[]·complete evidence chain은 원 의미를 보존한다. 누락/다른 Revision을 skip하거나 total을 보정하지 않는다.
정상 조회는 Compute poll·grant·새 dispatch를 만들지 않는다. raw-only 뒤 retained 결과/근거와 raw URL 접근은 다르다.

Run list의 total/items는 한 statement 안에서 읽는 projection을 우선한다. 아래는 **ID 페이지 부분만 보이는 SQL shape**다.
실제 Port는 전체 Run union을 반환하며 부모 권위·cross-module snapshot은 [조회 설계](../analysis-storage/read-models-and-evidence.md)의 bound read callback이 맡는다.

```sql
-- candidate_*는 존재가 확정되지 않은 설계 이름. :parameter는 설명용이다.
WITH visible AS NOT MATERIALIZED (
    SELECT id, created_at
    FROM candidate_analysis_run
    WHERE owner_key = :owner_key AND book_id = :book_id
      AND exposure = 'NORMAL'
), selected AS (
    SELECT id, created_at FROM visible
    ORDER BY created_at DESC, id COLLATE "C" ASC
    LIMIT :page_size OFFSET :checked_offset
)
SELECT (SELECT count(*) FROM visible) AS total,
       COALESCE((SELECT jsonb_agg(id ORDER BY created_at DESC, id COLLATE "C" ASC)
                 FROM selected), '[]'::jsonb) AS selected_ids;
```

NORMAL은 내부 노출 구분 후보로, PENDING/RUNNING의 정상 Run도 목록에 포함한다. 결과의 published-only 조건과 혼동하지 않는다.
없는 parent를 total=0으로 성공시키지 않는다. 빈/초과 page에도 정확 total을 반환하며 단순 window count만으로 total을 잃지 않는다.
page 사이 snapshot 동결은 보장하지 않고 count 전체 비용·offset·query plan은 후속 측정한다. LIMIT만으로 DB 메모리/시간이 bounded라는 뜻이 아니다.
복수 SELECT/모듈 조회는 같은 실제 짧은 read Tx의 parent 공유 잠금 후보와 전체 관련 writer 참여를 검증한다.
Object read는 그 Tx 밖에서 수행하고 원 immutable descriptor·최종 current Guard/availability를 재확인한다.
Run list의 binary ID tie-break 후보와 section/selection의 정본 UTF-16 순서는 별개다.

## APC-P04 RunStore.LoadByID/Update

Load는 current owner/parent·data/control 권한·필요 lock 아래 bounded Run Snapshot을 Restore한다.
전체 결과/근거 배열·장기 iterator를 Root에 attach하지 않는다. Query View를 변경 Aggregate로 캐스팅하지 않는다.
Update는 expected version과 승인된 runtime/progress 변화만 저장한다. source/config/version·input binding·result/COMPLETED·pointer/ACK는 전용 원자 능력이다.
FAILED도 P11 FinishFailure의 원자 단위이며 Run만 terminal로 만드는 일반 Update를 허용하지 않는다.

```sql
-- parent/Record Guard는 같은 Tx에서 이미 검증한다. 이 WHERE 자체가 그 권한을 대신하지 않는다.
UPDATE candidate_analysis_run
SET progress_stage = :allowed_progress, version = version + 1, updated_at = :metadata_time
WHERE id = :run_id AND owner_key = :owner_key
  AND version = :expected_version AND status = :expected_status
RETURNING id, version;
```

메서드는 old Root/version/상태에서 allowed 전이를 검증하며 SQL 인자로 arbitrary field/status를 받지 않는다.
영향 0건이면 old proof로 결과를 추측하지 않는다. version overflow는 저장 이상이며 n→n+1 receipt는 commit 전 provisional이다.
부분 저장 실패는 callback error/rollback이고, actual commit UNKNOWN은 원 receipt/fence로 해소한다.

## APC-P05 RequestFence·claim

AcquireRequestFence는 owner+operationId+key namespace를 직렬화할 뿐 fingerprint/Replay 판정을 반환하지 않는다.
현재 parent/Guard 확인 뒤 CompareRequestClaim이 New/Replay/conflict를 판정하고 New의 CompleteRequestClaim은 resource/원 receipt와 함께 같은 Tx에 저장한다.
Book/Revision를 namespace에 추가해 same-key/different-parent 충돌을 우회하지 않는다. key의 저장 표현/보호와 원 fingerprint는 정본을 따른다.

후보 물리는 nullable resource의 같은 row 또는 별도 fence row다. 처음 fence를 business Tx보다 앞선 독립 Tx에 commit하지 않는다.
`INSERT ... ON CONFLICT DO NOTHING` 뒤 영향 0건을 정상 Replay로 단정하지 않는다. READ COMMITTED에서는 충돌 행이
그 INSERT snapshot에 보이지 않을 수 있으므로 다음 statement의 잠긴 current row를 읽고 원 fingerprint/상태를 비교한다.
한 statement의 INSERT RETURNING/UNION SELECT가 항상 기존 receipt를 반환한다고 가정하지 않는다.
근거: [PostgreSQL 17 isolation](https://www.postgresql.org/docs/17/transaction-iso.html).

기존 incomplete/NULL resource row는 RunID 0/빈 문자열·New/정상 Replay가 아니다. 미commit reservation과 legacy 손상을 구분해 복구한다.
request receipt의 resource kind/정확 RunID는 legacy Long/UUID·신규 Snowflake와 별도로 매핑한다.
Root purge 뒤 정당한 control receipt 보관은 정상 admission/read 권한과 다르다. Root FK cascade로 receipt를 임의 삭제하지 않는다.

## APC-P06 AdmissionWriter.Admit

입력은 원 request intent/처음 resolved Config·VersionSet·publish 의도·exact source/eligibility proof·준비한 RunID다.
외부 authority/registry와 Snowflake 발급은 Tx 밖이며 이 자료는 같은 Tx의 final Guard/source 확인을 대체하지 않는다.
New는 request fence→carrier/필요 parent→current Guard→logical claim 뒤 Run PENDING/QUEUED·preparation/Dispatch·원 pin·mapping/receipt를 함께 저장한다.
Replay/Existing은 원 full binding/현재 접근을 확인하고 새 Run/Artifact/Dispatch를 만들지 않는다. V2 부재는 Run/Artifact/dispatch 이전 거절이다.
각 DML/unique/CAS 실패는 전체 rollback한다. 일반 Run Insert만 공개 생성 경로로 제공하지 않는다.

논리 claim은 same canonical key의 active/success를 직렬화하되 source/publish 충돌·새 FAILED Run 허용은 AP01에서 먼저 채택해야 한다.
같은 content의 다른 Revision을 원 Run에 재라벨하거나 SQL unique key 편의를 위해 원 logical hash에 새 필드를 추가하지 않는다.

## APC-P07 PrepareInputs/BindInputOnce

PrepareInputs는 Run/source·원 preparation incarnation·현재 claim과 candidate resource 소유/정리 의도를 저장하고 작은 ref를 반환한다.
export/Storage/bytes/hash 검증은 Tx 밖에서 수행한다. BindInputOnce는 원 준비 ref·두 완전 descriptor/InputIdentity/hash·adoption을 받는다.
새 Tx에서 parent/data Guard·현재 claim/intent·원 source/config/version과 Run version을 재확인한다.

후보 물리는 complete pair descriptor를 먼저 저장하고 Run이 그 불변 ref 하나를 가리키게 하는 방식이다.
Run마다 pair는 한 번만 채택하며 descriptor의 두 입력/identity와 Run ref·hash·채택 자원 기록은 **같은 Tx**다.
partial pair/빈 hash를 nullable 정상값으로 저장하지 않는다. pending absence와 complete binding을 명시적으로 구분한다.
기존 pair는 전체 tuple이 같을 때 원 Existing receipt, 다르면 binding conflict다. CAS 0건을 같은 hash라는 이유로 성공시키지 않는다.
commit UNKNOWN/lease 교체는 원 fence/intent/receipt로 복구하고 채택 가능성이 남은 파일을 orphan으로 정리하지 않는다.
