# Book 삭제의 PRIMARY_DATA 확정

`BookWorker.PurgePrimary`는 두 선행 체크포인트가 기록된 `PURGING_PRIMARY` 요청의
TradingRecord DB 행을 정리한다. 현재 구현은 정규화와 Record에 한정되며, Analysis·재처리 범위가 있는 요청은
선행 증거 조건에서 보류한다.

1. Account → Book → 삭제 요청 순으로 잠그고 현재 lease·세대·실행 기한을 확인한다.
   `COMPUTE_RUNTIME`, `TEMPORARY_COPIES`와 현재 Session·Artifact·Revision·Run·attempt·dispatch를
   원 작업 집합과 다시 대조한다.
2. 기존 Session tombstone을 보존하고 필요한 tombstone을 추가한다. Book·Session 포인터를 끊은 다음
   Ledger 하위 행과 근거, 로컬 정규화 staging·Run, grant·Artifact, Session, Book 순으로 정리한다.
   Native Origin이 설치된 스키마에서는 대상 Session의 연결만 정리하고 공유 메타데이터 archive를 보존한다.
3. 각 대상 테이블의 부재와 Session tombstone을 확인한다. 신선한 DB 시각으로 lease·24시간 기한을
   재확인하고 `PRIMARY_DATA`를 lease 반환과 함께 커밋한다. 어느 쓰기나 확인이 실패해도 같은 Tx가
   롤백된다. 제한된 수의 집합 SQL을 사용하며, 대형 Book의 트랜잭션 비용과 운영 lease 예산은 별도로 검증해야 한다.

정규화의 원격 부재 증거를 확인한 뒤 로컬 staging을 정리한다. 기존 `PENDING` ACK의 disposition과
식별자는 보존하고 종료된 ACK 행을 정리한다. 기존 요청·Book/Session tombstone·멱등 매핑·원 작업 집합과
Object 정리용 locator도 보존한다. 다음 claim은 Book 본체 없이도 같은 요청의 체크포인트와 부재를
재확인할 수 있다. Book의 부재만 관측된 경우에는 새 체크포인트를 만들지 않는다.

[격리 PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/primary_data_test.go)는
Core FK를 투영한 fixture에서 다른 Book과 공유 archive 보존, 증거 손상, root 삭제 누락과 쓰기 실패 뒤
롤백, 쓰기 중 lease 만료, COMMIT 응답 유실 후 재선점을 확인한다.

이 단계의 요청은 `PURGING_PRIMARY`에 머문다. [DERIVED_RESULTS와 PURGING_OBJECTS 진입](BOOK_DELETION_OBJECT_PURGE_ENTRY.md)은
원 작업 집합과 DB 부재를 재검증한다. 외부 Object·키 정리와 Worker Main 스케줄링은 후속 범위다.
