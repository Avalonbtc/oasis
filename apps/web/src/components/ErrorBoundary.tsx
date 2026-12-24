import React from 'react';

interface State {
  hasError: boolean;
  message: string;
}

export class ErrorBoundary extends React.Component<{ children: React.ReactNode }, State> {
  state: State = { hasError: false, message: '' };

  static getDerivedStateFromError(error: Error): State {
    return { hasError: true, message: error.message || '未知界面错误' };
  }

  componentDidCatch(error: Error) {
    console.error('Oasis UI ErrorBoundary caught:', error);
  }

  render() {
    if (this.state.hasError) {
      return (
        <div className="error-boundary">
          <img src="/oasis-mark-dark.svg" alt="Oasis" width={40} height={40} />
          <h2>界面渲染异常</h2>
          <p className="muted">{this.state.message}</p>
          <button
            className="btn btn-primary"
            onClick={() => {
              this.setState({ hasError: false, message: '' });
              window.location.reload();
            }}
          >
            重新加载控制台
          </button>
        </div>
      );
    }
    return this.props.children;
  }
}
