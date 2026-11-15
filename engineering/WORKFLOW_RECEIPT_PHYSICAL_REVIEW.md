# Receipt 물리 관계·SQL 잠금 설계 검토

작성일:2026-11-15. Go 기준 `c3a9e8635a34f81910093e350097a1475b228fd6`, Context 후보 `fafdb2bc6a021cb658d5dac7f371b12b08c7d627` / [PR](https://github.com/refinvest-dev/context/pull/76).
선행 [Go #72](https://github.com/refinvest-dev/trading-review-api/pull/72) 병합을 재확인하고 새 문서 설계를 진행했다.

## 결과

[제품 경계](../docs/design/workflow-receipt-storage/contract-boundaries.md)에 Context ADR-082 DRAFT의 closed nested·시각 비교·정확 byte/depth/cardinality 권고와 미채택 상태를 연결했다.
Context 후보는 canonical 소유 문서이며 Go/integration에 제품 정본을 복제하지 않는다. ADR-080/081 확정 사항을 바꾸지 않는다.
[물리 모델](../docs/design/workflow-receipt-storage/physical-model.md)에 profile/slot/lookup/ledger/diagnostic/scope binding 여섯 relation·column 타입/PK/unique/FK/index 후보를 정리했다.
[SQL/잠금](../docs/design/workflow-receipt-storage/sql-and-lock-plan.md)은 빈 key의 advisory fence·profile SHARE 선행·slot/lookup/Guard/control·전환 CAS/해제를 상세화했다.
[수용 계획](../docs/design/workflow-receipt-storage/physical-review-and-acceptance.md)에 대안·DB 제약 한계·모든 writer 경합/복원·미해결 실제 FK/이력을 연결했다.
일반 WFP의 plaintext INSERT fence 예시와 새 암호화 receipt의 물리 우선안을 구분하고 기존 key-first graph에 기술 profile 선행 조건을 보완했다.

## 실제 확인

여섯 저장소 local/remote main·사용자 수정·GitHub 접근·Context #75/Go #72 병합을 조사했다.
작성 전 Core `c450aeb331bdc90d5cb1cdca5a2638012a1f7d91`에서 Context `0f089d1a317466e8df635e6a48eb5b0ff7d593d6` 문서63개 sync 성공을 확인했다.
Context 후보의 변경은 문서뿐이며 Markdown 회귀3개와 Analytics 정적 계약 검사/전체 상대 링크406개를 통과했다.
PostgreSQL17 공식 row/advisory lock·isolation·constraint 문서를 읽고 SHARE/KEY SHARE 차이·transaction advisory 수명·CHECK/FK 범위를 대조했다. 실제 SQL을 실행한 것은 아니다.
문서 상대 링크/anchor·고정 source·fence/공백·허용 변경 범위·전체 Go 링크·보호 파일20개를 검사하고 최종 집계/정확 head CI·read-only 전파 계획은 PR/로컬 기록에 남긴다.

## 미실행/후속

새 OpenAPI/checker/hash/vector·schema/SQL 파일·Go 업무/crypto/Store/HTTP/Worker·migration은 추가하지 않았다. 문서 SQL은 미실행이다.
실제 DDL/EXPLAIN/pg_locks·global profile/advisory/unique/FK 경합·CAS/UNKNOWN·실제 부재·키 회전/backup restore·legacy inventory·HTTP/부하/E2E는 미실행이다.
Context merge 뒤 최신 snapshot/marker sync·consumer 반영을 확인해야 하며 candidate read-only plan은 실제 snapshot 적용 증거가 아니다.
문서/CI는 ADR-082 채택·전체 control DRAFT 채택·업무 구현/운영 활성화가 아니다. 다음은 후보 정책 검토와 실제 FK/권한/이력·격리된 검증 범위를 정리하는 것이다.
