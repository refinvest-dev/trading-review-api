# 삭제와 복합 재처리

[Workflow 상세 설계](../design/workflow/README.md)에서 모듈 소유 Domain·삭제/재처리·C/Q/Result/참여 Tx와
기존 수용 계획·미채택 정책/구현 전 조건을 읽는다. 아래는 경계 요약이며 runtime 완료가 아니다.

TradingRecord는 Scope Guard/Generation/Tombstone과 DeletionRequest/checklist를 소유한다.
Analysis cleanup 진행은 접근 허용의 권위가 아니다. Workflow는 각 모듈 checkpoint로 재개한다.

삭제 요청 Tx: scope 잠금 → owner/scope 확인 → 접근 차단 → 요청 시점 대상/count 고정 →
generation/tombstone/request/checklist → Analysis 취소·차단 → commit.
모든 관련 write/publication/grant 경로가 동일 잠금 규칙에 참여해야 한다.
진행 중 조회·이미 발급된 URL 철회는 별도 정책이며 DB Guard만으로 철회됐다고 주장하지 않는다.
기존 job-bound 단기 grant 규칙을 보존하며 외부 영구 URL을 도입하지 않는다.

Raw-only: raw 삭제와 관련 normalization 무효화, 기존 Ledger/Analysis 보존.
Book scope: 해당 Book 접근·실행·발행 차단 및 전체 대상 purge.
불변 sourceDeletionGeneration과 현재 scope generation을 혼용하지 않는다.
purge는 Compute 실제 부재/object/key/DB/grant 정리를 확인하고 checkpoint를 기록한다.
TTL/취소 접수/lease 만료만으로 COMPLETED로 바꾸지 않는다.

복합 재처리: R1/A1 유지 → R2 비공개 staging → A2 비공개 staging → version/hash/lineage/generation
검증 → 단일 Tx에서 두 결과/Book pointers/lineage/ReprocessingRun 완료 → 공개.
R2를 먼저 일반 발행하지 않는다. Analysis 준비는 reprocessing에 한정된 내부 staging capability를
통해 R2를 읽으며 일반 published Revision reader의 접근 조건을 느슨하게 바꾸지 않는다.
실패·취소·최종 Tx 실패 시 R1/A1 유지, staging은 복구 가능한 cleanup으로 제거한다.

Workflow가 직접 양쪽 DB table을 갱신하지 않는다. 각 모듈의 Tx 참여 contract를 호출한다.
재처리 상태 및 분석 checkpoint의 부분 준비는 허용하되 부분 공개는 금지한다.

## 추가 정합성 검토

Raw-only 삭제는 Book generation 전체를 무효화하는 구현으로 단순화하지 않는다.
같은 Book 내 분석 발행과 Raw 삭제의 잠금 참여 범위는 3단계 SQL/세대 설계에서 증명한다.
비공개 staging도 owner·scope·retention을 가지며 삭제 대상 목록과 crash cleanup에 포함한다.
Go가 Object를 이미 수신해도 Compute purge 완료를 추정하지 않는다. DB pointer rollback과
외부 object 삭제는 별도 복구 경로다. 최종 공개 Tx 후 외부 작업 실패 때문에 공개 결과를 임의로
숨기거나 R1/A1로 되돌리는 보상 동작을 도입하지 않고 정본 lifecycle 계약을 따른다.

## 재처리 유형과 기존 상태 보존

R2+A2 원자적 공개는 새 Ledger와 새 Analysis를 함께 요청한 복합 재처리에 적용한다.
분석만 재실행하면 기존 Revision에 고정된 A2를 만들고, Ledger만 요청한 경우에는 요청 범위의
새 Revision을 발행한다. 각 유형의 latest pointer 선택은 context의 requested output/compatibility
의미를 따르며 모든 재처리에 R2와 A2를 강제로 생성하지 않는다.
Ledger-only 요청의 latestAnalysis 유지/해제 정책도 기존 정본과 대조해 확정하며 임의로 선택하지 않는다.

기존 ACCEPTED ImportSession을 RECEIVED/VALIDATING으로 되돌려 일반 normalization 경로를
재사용하지 않는다. 원본 Session/Revision provenance는 보존하고 ReprocessingRun과 child 실행의
identity·Session 연결·staging 소유를 명시해야 한다. 정확한 child Run 상태/DDL은 context 계약과
3단계 검증을 완료한 뒤 정하며, 기존 active-session unique를 제거하는 것으로 해결하지 않는다.

삭제 Worker는 정상 Guard 차단과 구분된 제한적 제어 권한으로 checkpoint/purge를 진행한다.
이미 공개된 Revision 접근을 풀지 않고도 object/key·runtime의 실제 부재를 검증할 수 있어야 한다.
