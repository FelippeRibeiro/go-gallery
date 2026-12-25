package handler

// AguardarSobras espera os encerramentos em segundo plano (só nos testes).
func AguardarSobras() { sobras.Wait() }
