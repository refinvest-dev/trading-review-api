# Raw-only Compute 정규화 삭제 연동 검증

[Raw-only 실행 Store](RAW_ARTIFACT_DELETION_EXECUTION_VERIFICATION.md)에
[격리 Compute 실행 진입점](../internal/modules/tradingrecord/raw_artifact_deletion.go)을 연결했다.
한 번의 호출은 현재 lease가 허용한 한 Run을 처리하거나, 대기 중인 Run이 없으면 `COMPUTE_RUNTIME` 체크포인트를
확인한다. 처리된 Run receipt와 새 체크포인트는 각 결과를 저장하는 Tx에서 lease를 반환한다.

[기존 Compute 클라이언트](../internal/modules/tradingrecord/internal/adapter/outbound/compute/deletion/client.go)의
HTTPS 전송과 응답 decoder를 Raw-only에서도 사용한다. `PUT /trading-review/normalization-runs/{id}/deletion`에
job ID 대신 Run ID, Session ID, 불변 source generation, Raw-only 요청 ID와 generation을 보낸다.
다섯 값이 정확히 결속된 `PENDING` 또는 `ABSENT`만 Raw-only 실행 Store에 넘긴다.

계획 Tx는 HTTPS 호출 전에 종료한다. 호출은 request lease·원 삭제 기한 중 빠른 시각과 별도 Compute 요청 timeout의
영향을 받는다. 응답은 새 Tx에서 현재 lease와 원 작업 목록을 다시 확인한 경우에만 저장한다.
`404`, `409`, 전송 장애, 다른 identity의 응답은 호출자에게 오류로 반환하며 부재를 기록하지 않는다.
정상 `PENDING`은 지정된 간격 뒤 재시도한다. 의존성 실패의 운영 backoff와 Worker 스케줄링은 후속이다.

[PostgreSQL·HTTPS fixture](../internal/modules/tradingrecord/tests/integration/bookdeletion/raw_artifact_normalization_test.go)로
다음 경로를 실행했다.

- 내부 서비스 자격과 기존 wire, source generation과 request generation의 분리, 호출 중 request row 무잠금.
- `404/409` 및 잘못 결속된 `ABSENT` 거절, `PENDING` 이후 release·재선점.
- HTTP 동안 lease가 변경된 경우 정상 `ABSENT`도 저장 거절. 새 lease에서 확인한 결과만 저장하고 호출 없이 체크포인트 확정.

실제 Python Compute 프로세스의 실행 자원 부재, Worker Main, Storage와 남은 체크포인트, 상위 삭제·Core 경로 및
운영 절차는 후속 검증 범위다.
