# control clock·키 해제·복원

정본은 [ADR-081](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/docs/TRADING_REVIEW_REPROCESSING_RECEIPT_RETENTION.md)이다. 삭제된 ID를 재사용/재활성화하지 않는다.
정당한 차단 만료 뒤에는 해당 과거 key의 replay/차단 보장 범위가 끝난다. 클라이언트는 새 요청마다 새 key를 사용한다.

## 완료/복구 anchor와180일

최소 차단은 기존 삭제 control의 완료/복구 clock에 결속한다. 원장 전환 시점·Worker 최초 선점·HTTP 재요청 시각으로180일을 시작하지 않는다.
아직 미완료/FAILED이거나 완료/복구 anchor가 확인되지 않으면 expiry 미정의 차단이다. NULL expiry를 이미 만료된 것으로 처리하지 않는다.
anchor revision/policy와 그로부터 계산한 expiry의 일관성을 검증한다. 일반 retry/renew로 anchor를 바꾸지 않는다.
실제 restore control의 clock 조정은 기존 정책을 따르며 변경된 revision을 다시 확인한다. 단순 복원 wall-clock을 새로운 임의 TTL로 채택하지 않는다.
과거 due 목록만 읽고 현재 control을 생략하면 복구 중인 예약을 해제할 수 있다. 잠금 뒤 현재 UTC/anchor revision을 재검증한다.

## 해제 Tx의 조건

1. bounded release work를 claim/계획하고 commit한다. 새 Tx에서 **기존 key 예약부터** 잠근다.
2. 예상 slot incarnation과 현재 retired 표현·scope/control 결속으로 필요한 row 집합을 확정한다. 선행 read만으로 claim/control 권위를 확정하지 않는다.
3. carrier부터 control/work까지 공통 rank로 잠근 뒤 현재 incarnation/row version·claim/phase·실제 완료/복구·anchor revision/policy·post-lock now >= expiry를 최종 확인한다.
4. 필요한 payload purge/실제 부재 checkpoint가 충족되고 원 미해결 효과/UNKNOWN을 임의 폐기하는 경로가 아닌지 확인한다.
5. 허용된 최소 예약만 조건부 해제하고 그 작업의 필요한 최소 완료 증거를 같은 Tx로 기록한다. 실패하면 모두 rollback한다.

DELETE/expiry/SELECT miss 하나로 live 원장·UNKNOWN key를 풀지 않는다. control 부모가 없거나 coverage/복구 권위가 불충분하면 해제 근거가 없다.
후속 작업 receipt의 정확 저장/보관은 control의 기존 허용 범위를 따른다. 정상 payload/과거 key의 영구 이력을 새로 보관하는 정책은 도입하지 않는다.

### 동시 admission과 ABA

해제와 동시 insert는 동일 owner+operation+key 유일성/fence에 의해 직렬화돼야 한다. 실제 DELETE/INSERT·unique 대기·snapshot 동작은 SQL 경합으로 검증한다.
합법적 해제 commit 전에는 새 admission이 예약을 덮지 못한다. 이후에도 현재 target auth/Guard·logical active/success·완전 pin을 새로 검증한다.
삭제된 원 target은 계속 접근 거절이다. 허용된 다른 target의 새 admission은 새 slot incarnation이며 과거 receipt를 계승하지 않는다.
오래된 Worker가 같은 key와 같은 숫자 row version을 보더라도 incarnation이 다르면 정리/해제/재결속할 수 없다.
해제 직후 잠금 대상 row가 없다는 사실도 과거 UNKNOWN의 미접수 증거가 아니다. 원 operation/authority/fence 복구 규칙은 유지한다.

## backup restore

backup 최대30일·quarantine·tombstone/control 재적용의 기존 정책을 따른다. 복원 DB를 즉시 public admission/Worker에 연결하지 않는다.
검증 순서는 다음과 같다.

1. 신뢰할 현재 삭제/control 자료와 운영 복구 범위·시점·scope/incarnation을 확보한다. business root 부재만으로 완료를 추론하지 않는다.
2. 현재 차단/삭제를 재적용해 삭제된 원장/진단·만료 진단을 다시 활성화하지 않는다. 유효한 namespace 예약/최소 control은 보존한다.
3. 합법적으로 해제된 과거 예약을 backup에서 다시 살리지 않고, 현재 유효한 새 incarnation도 과거 Worker가 지우지 못하게 한다.
4. 원 commit UNKNOWN·진행 intent·예약/decision 유실 가능성을 권위 자료로 조정한다. 근거 부족은 quarantine/복구 미완료이며 새 key 자동 접수가 아니다.
5. 실제 부재·예약 충돌·clock/anchor·최신 control coverage와 인계 검증 뒤에만 해당 범위의 재개를 판단한다.

삭제 ledger만으로 backup 이후의 모든 정상 admission/키 해제 이력이 자동 복구되는 것은 아니다.
backup RPO·현재 control 저장소의 coverage/무결성·원 request/operation 복구 근거·보호 key 회전/복원 가용성을 운영 계획에서 확인해야 한다.
이 공백을180일 이후 모든 key를 영구 보관하는 임의 정책으로 메우지 않는다. 기존 보장 범위와 실제 복구 가능 범위를 구분한다.
원 ID/hash/token/profile을 재계산하거나 snapshot의 옛 Member/Book을 재활성화하지 않는다. Core/Go 단일 writer 인계도 복원 후 다시 확인한다.

## 구현 전 gate

header/control의 root 독립 lookup·CAS/유일성·정당한 만료 조건·보호 key 회전·restore 권위 자료가 모두 필요하다.
현재 문서는 실제 backup 생성/복구·키 회전·SQL 경합·actual absence의 증거가 아니다. [기존 수용 계획 연결](review-and-acceptance.md)에서 미실행으로 관리한다.

## 보호 lookup epoch와 복원

[key/control 상세](key-and-control-protection.md)의 현재 권위 lookup epoch·capsule key/profile 가용성을 restore quarantine에서 확인한다.
snapshot의 옛 tag/index/profile만으로 정상 lookup을 열거나 구/신 epoch를 독립 namespace로 취급하지 않는다. 보호 key 누락은 key miss/미접수 증거가 아니다.
정비 전환의 shadow coverage·원 전환 commit UNKNOWN·현재 예약 incarnation/control을 검증하고 최신 권위 자료와 조정한다.
원장/진단 key와 최소 capsule/control key의 수명을 구분한다. 복원/회전을 이유로 삭제 payload·해제된 예약·원 decision을 재생성하지 않는다.
